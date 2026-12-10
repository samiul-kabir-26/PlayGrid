#!/usr/bin/env bash
# End-to-end smoke test for the Game Platform. Requires Docker, curl, jq, zip.
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
TMP="$(mktemp -d)"
PG_NAME="game-platform-smoke-pg-$$"
API_PORT=18089
API_PID=""
BASE="http://127.0.0.1:$API_PORT"
PASS=0

cleanup() {
  local code=$?
  if [ -n "$API_PID" ] && kill -0 "$API_PID" 2>/dev/null; then
    kill "$API_PID" 2>/dev/null || true
    wait "$API_PID" 2>/dev/null || true
  fi
  docker rm -f "$PG_NAME" >/dev/null 2>&1 || true
  if [ $code -ne 0 ]; then
    echo "--- API log ---"
    [ -f "$TMP/api.log" ] && tail -60 "$TMP/api.log" || true
  fi
  rm -rf "$TMP"
  exit $code
}
trap cleanup EXIT INT TERM

fail() { echo "FAIL: $*" >&2; exit 1; }
ok() { PASS=$((PASS + 1)); echo "  ✓ $*"; }

RESP=""
STATUS=""
BODY=""
request() {
  local method=$1 path=$2 token=${3:-} data=${4:-}
  local args=(-sS -X "$method" "$BASE$path" -H "Content-Type: application/json")
  [ -n "$token" ] && args+=(-H "Authorization: Bearer $token")
  [ -n "$data" ] && args+=(-d "$data")
  RESP="$(curl "${args[@]}" -w $'\n%{http_code}')"
  STATUS="${RESP##*$'\n'}"
  BODY="${RESP%$'\n'*}"
}

expect_status() {
  local want=$1 label=$2
  [ "$STATUS" = "$want" ] || fail "$label: expected HTTP $want, got $STATUS: $BODY"
  ok "$label"
}

expect_jq() {
  local filter=$1 label=$2
  echo "$BODY" | jq -e "$filter" >/dev/null || fail "$label: body did not match $filter: $BODY"
  ok "$label"
}

echo "== infrastructure =="
docker run -d --rm --name "$PG_NAME" \
  -e POSTGRES_USER=game_platform -e POSTGRES_PASSWORD=game_platform \
  -e POSTGRES_DB=game_platform -p 127.0.0.1::5432 postgres:16-alpine >/dev/null || fail "could not start postgres"
for _ in $(seq 1 60); do
  docker exec "$PG_NAME" pg_isready -U game_platform -q 2>/dev/null && break
  sleep 1
done
PGPORT="$(docker port "$PG_NAME" 5432/tcp | head -1 | awk -F: '{print $NF}')"
[ -n "$PGPORT" ] || fail "could not determine postgres port"
ok "postgres ready on port $PGPORT"

echo "== build and start API =="
(cd "$ROOT" && go build -trimpath -o "$TMP/game-platform" ./cmd/api) || fail "go build failed"
mkdir -p "$TMP/games"
JWT_SECRET=dev-only-change-me-please-32chars \
DATABASE_URL="postgres://game_platform:game_platform@127.0.0.1:$PGPORT/game_platform?sslmode=disable" \
PORT=$API_PORT GAME_STORAGE_DIR="$TMP/games" WEB_DIR="$ROOT/web" SDK_DIR="$ROOT/sdk/javascript" \
BOOTSTRAP_ADMIN_EMAIL=admin@example.com BOOTSTRAP_ADMIN_PASSWORD=admin-password-123 \
AWARD_WORKER_INTERVAL=1s MAX_AWARD_ATTEMPTS=3 LOG_LEVEL=error \
"$TMP/game-platform" >"$TMP/api.log" 2>&1 &
API_PID=$!

for _ in $(seq 1 60); do
  code="$(curl -s -o /dev/null -w '%{http_code}' "$BASE/internal/ready" || true)"
  [ "$code" = "200" ] && break
  sleep 0.5
done
[ "$(curl -s -o /dev/null -w '%{http_code}' "$BASE/internal/ready")" = "200" ] || fail "API did not become ready"
ok "API ready"

echo "== admin and catalogue =="
request POST /api/v1/auth/login "" '{"email":"admin@example.com","password":"admin-password-123"}'
expect_status 200 "bootstrap admin login"
ADMIN="$(echo "$BODY" | jq -r .token)"

request POST /api/v1/admin/games "$ADMIN" '{"name":"Smoke Game","slug":"smoke-game","shortDescription":"A validity test bundle"}'
expect_status 201 "register draft game"
GAME_ID="$(echo "$BODY" | jq -r .id)"
GAME_SLUG="smoke-game"

request GET /api/v1/games ""
expect_status 200 "public catalogue reachable"
expect_jq '.total == 0' "draft game is not listed"

echo "== bundle validation =="
BUNDLE="$TMP/bundle.zip"
mkdir -p "$TMP/bundle"
cat >"$TMP/bundle/game-manifest.json" <<'EOF'
{"manifestVersion":1,"gameId":"smoke-game","version":"1.0.0","name":"Smoke Game","entry":"index.html","orientation":"landscape","integrationSdk":"1","capabilities":["score","game-over"]}
EOF
echo '<!doctype html><html><body><h1>smoke</h1><script src="game-sdk.js"></script></body></html>' >"$TMP/bundle/index.html"
cp "$ROOT/sdk/javascript/game-sdk.js" "$TMP/bundle/game-sdk.js"
(cd "$TMP/bundle" && zip -qr "$BUNDLE" .)

# Dedicated multipart upload (the JSON helper cannot send files).
STATUS="$(curl -sS -o "$TMP/upload.json" -w '%{http_code}' -X POST \
  -H "Authorization: Bearer $ADMIN" -F "bundle=@$BUNDLE" \
  "$BASE/api/v1/admin/games/$GAME_ID/versions")"
BODY="$(cat "$TMP/upload.json")"
expect_status 201 "valid bundle uploaded"
expect_jq '.status == "READY" and .version == "1.0.0"' "version stored as READY"

# Malicious archive: path traversal must be rejected before storage.
mkdir -p "$TMP/bad"
cp "$TMP/bundle/game-manifest.json" "$TMP/bad/"
cp "$TMP/bundle/index.html" "$TMP/bad/"
echo 'alert(1)' > "$TMP/bad/evil.js"
(cd "$TMP/bad" && zip -qr "$TMP/bad.zip" .)
python3 - "$TMP/bad.zip" <<'PY'
import sys, zipfile
with zipfile.ZipFile(sys.argv[1], "a", zipfile.ZIP_DEFLATED) as z:
    z.writestr("../escape.js", "alert(1)")
PY
BAD_STATUS="$(curl -sS -o "$TMP/bad.json" -w '%{http_code}' -X POST \
  -H "Authorization: Bearer $ADMIN" -F "bundle=@$TMP/bad.zip" \
  "$BASE/api/v1/admin/games/$GAME_ID/versions")"
BODY="$(cat "$TMP/bad.json")"
STATUS="$BAD_STATUS"
expect_status 422 "path-traversal bundle rejected"
expect_jq '.error.code == "bundle_invalid"' "rejection has bundle_invalid code"

echo "== policy and publishing =="
request PUT "/api/v1/admin/games/$GAME_ID/points-policy" "$ADMIN" '{"enabled":true,"eventMappings":[{"eventType":"game_completed","pointsAction":"MINI_GAME_COMPLETION","triggerMode":"once_per_session","requiresValidation":true,"validationLevel":1,"enabled":true}]}'
expect_status 200 "create points policy"
expect_jq '.version == 1 and .enabled == true' "policy version active"

request POST "/api/v1/admin/games/$GAME_ID/submit-review" "$ADMIN" '{}'
expect_status 200 "submit for review"
expect_jq '.status == "REVIEW"' "status is REVIEW"

request POST "/api/v1/admin/games/$GAME_ID/publish" "$ADMIN" '{}'
expect_status 200 "publish game"
expect_jq '.status == "PUBLISHED"' "status is PUBLISHED"

request GET /api/v1/games ""
expect_jq '.total == 1' "published game appears in catalogue"

echo "== player session and events =="
request POST /api/v1/auth/register "" '{"email":"player@example.com","password":"player-password","displayName":"Smoke Player"}'
expect_status 201 "register player"
PLAYER="$(echo "$BODY" | jq -r .token)"

request GET /api/v1/admin/games "$PLAYER"
expect_status 403 "player cannot access admin API"

request POST /api/v1/game-sessions "$PLAYER" "{\"gameSlug\":\"$GAME_SLUG\"}"
expect_status 201 "create game session"
SESSION_ID="$(echo "$BODY" | jq -r .session.id)"
LAUNCH="$(echo "$BODY" | jq -r .launchToken)"
GAME_URL="$(echo "$BODY" | jq -r .gameUrl)"
[ "$SESSION_ID" != "null" ] && [ "$LAUNCH" != "null" ] || fail "session response missing fields"
ok "session and launch token issued"

EVENT_ID="$(cat /proc/sys/kernel/random/uuid)"
RESP="$(curl -sS -X POST "$BASE/api/v1/game-sessions/$SESSION_ID/events" \
  -H 'Content-Type: application/json' -H "X-Launch-Token: $LAUNCH" \
  -d "{\"eventId\":\"$EVENT_ID\",\"eventType\":\"game_start\",\"sequence\":1,\"payload\":{}}" -w $'\n%{http_code}')"
STATUS="${RESP##*$'\n'}"; BODY="${RESP%$'\n'*}"
expect_status 201 "accept game_start event"

COMPLETION_ID="$(cat /proc/sys/kernel/random/uuid)"
RESP="$(curl -sS -X POST "$BASE/api/v1/game-sessions/$SESSION_ID/events" \
  -H 'Content-Type: application/json' -H "X-Launch-Token: $LAUNCH" \
  -d "{\"eventId\":\"$COMPLETION_ID\",\"eventType\":\"game_completed\",\"sequence\":2,\"payload\":{\"score\":500,\"level\":2}}" -w $'\n%{http_code}')"
STATUS="${RESP##*$'\n'}"; BODY="${RESP%$'\n'*}"
expect_status 201 "accept game_completed event and queue an award"
expect_jq '.award.pointsAction == "MINI_GAME_COMPLETION"' "outbox row created by policy"

RESP="$(curl -sS -X POST "$BASE/api/v1/game-sessions/$SESSION_ID/events" \
  -H 'Content-Type: application/json' -H "X-Launch-Token: $LAUNCH" \
  -d "{\"eventId\":\"$COMPLETION_ID\",\"eventType\":\"game_completed\",\"sequence\":2,\"payload\":{}}" -w $'\n%{http_code}')"
STATUS="${RESP##*$'\n'}"; BODY="${RESP%$'\n'*}"
expect_status 200 "repeated event is idempotent"
expect_jq '.duplicate == true' "duplicate flagged, no second award"

RESP="$(curl -sS -X POST "$BASE/api/v1/game-sessions/$SESSION_ID/events" \
  -H 'Content-Type: application/json' -H "X-Launch-Token: $LAUNCH" \
  -d "{\"eventId\":\"$(cat /proc/sys/kernel/random/uuid)\",\"eventType\":\"game_completed\",\"sequence\":2,\"payload\":{}}" -w $'\n%{http_code}')"
STATUS="${RESP##*$'\n'}"; BODY="${RESP%$'\n'*}"
expect_status 409 "reused sequence rejected"

RESP="$(curl -sS -X POST "$BASE/api/v1/game-sessions/$SESSION_ID/events" \
  -H 'Content-Type: application/json' -H "X-Launch-Token: definitely-wrong" \
  -d "{\"eventId\":\"$(cat /proc/sys/kernel/random/uuid)\",\"eventType\":\"game_start\",\"sequence\":3,\"payload\":{}}" -w $'\n%{http_code}')"
STATUS="${RESP##*$'\n'}"; BODY="${RESP%$'\n'*}"
expect_status 401 "forged launch token rejected"

echo "== award processing =="
AWARD_STATUS=""
for _ in $(seq 1 30); do
  request GET "/api/v1/game-sessions/$SESSION_ID/awards" "$PLAYER"
  AWARD_STATUS="$(echo "$BODY" | jq -r '.items[0].status // ""')"
  [ "$AWARD_STATUS" = "PROCESSED" ] && break
  sleep 0.5
done
[ "$AWARD_STATUS" = "PROCESSED" ] || fail "award was not processed, last status: $AWARD_STATUS ($BODY)"
ok "outbox worker processed the award"
expect_jq '.items | length == 1' "exactly one award for the session"

request POST "/api/v1/game-sessions/$SESSION_ID/complete" "$PLAYER" '{}'
expect_status 200 "complete session"
expect_jq '.status == "COMPLETED"' "session is COMPLETED"

request GET /api/v1/me/game-history "$PLAYER"
expect_status 200 "load play history"
expect_jq '.total == 1 and .items[0].awardsProcessed == 1' "history records the processed award"

echo "== assets and admin reporting =="
ASSET_CODE="$(curl -s -o "$TMP/asset.html" -w '%{http_code}' "$BASE$GAME_URL")"
[ "$ASSET_CODE" = "200" ] && grep -q smoke "$TMP/asset.html" || fail "game asset was not served correctly ($ASSET_CODE)"
ok "game asset served"

request GET "/api/v1/admin/points-awards?sessionId=$SESSION_ID" "$ADMIN"
expect_status 200 "admin award reporting"
expect_jq '.items[0].status == "PROCESSED" and .items[0].pointsEngineReference != null' "award has engine reference"

request GET "/api/v1/admin/game-events?sessionId=$SESSION_ID" "$ADMIN"
expect_status 200 "admin event reporting"
request GET "/api/v1/admin/audit-logs?limit=100" "$ADMIN"
expect_status 200 "admin audit log"
expect_jq '.total > 0' "admin actions were audited"

echo
echo "SMOKE TEST PASSED ($PASS checks)"
