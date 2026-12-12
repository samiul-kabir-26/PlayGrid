# Game Platform

A Go service that hosts mini-games, orchestrates browser game sessions, validates gameplay events and maps eligible events to a **separate Points Engine**. This is the MVP described in the project plan (§18): a game hosting and orchestration service, not a game engine and not a replacement for the Points Engine.

## What is implemented

- Player accounts (email/password), roles, and admin authorization.
- Public catalogue with categories, search, featured games and pagination.
- Admin game registration with a full metadata model and explicit lifecycle:
  `DRAFT → UPLOADED → VALIDATING → CONFIGURATION → REVIEW → PUBLISHED → UNPUBLISHED/ARCHIVED`
- ZIP bundle upload with strict validation:
  - `game-manifest.json` at the bundle root, with schema and SDK compatibility checks
  - path-traversal, absolute-path, backslash, duplicate and symlink rejection
  - allowed file-type list, entry-count, uncompressed-size and compression-ratio limits
  - immutable version storage with SHA-256 checksum
- Sandboxed iframe player, served from the API's static asset route, with conservative CSP.
- JavaScript Game SDK (`sdk/javascript/game-sdk.js`) and an optional lifecycle auto-adapter for unmodified games.
- Game sessions with short-lived launch tokens (stored only as SHA-256 hashes).
- Event ingestion authenticated by the launch token, with sequence, timestamp, payload-size, event-type and plausibility validation.
- Admin-configured, constrained points policies (no executable rules and no point amounts).
- Transactional outbox for award requests, idempotency keys, retry with exponential backoff and jitter, and a dead state.
- User play history, session award status, admin session/event/award exploration and an audit log.
- Migrations embedded in the binary, health/readiness endpoints, structured JSON logs, graceful shutdown.
- Vanilla web client: catalogue, login/register, player, admin console and game preview.
- Unit tests plus an end-to-end smoke script that exercises the complete flow against Postgres.
- `cmd/bundlecheck` for validating a ZIP with the same rules as upload.
- Phase 0 game audit and an implementation-status map in `docs/`.

## Not implemented (deliberately deferred)

- Source-code builds or `npm install` in the API. Only prebuilt static bundles are accepted.
- Arbitrary per-game Node.js servers.
- S3/CDN storage driver. `internal/storage` defines a `Store` interface with a local-disk implementation; the Docker volume stands in for object storage.
- A real Points Engine implementation. A development client records awards locally when `POINTS_ENGINE_URL` is empty; production requires the adapter to be confirmed against the real service.
- Multiplayer, leaderboards, tournaments, replay anti-cheat, multi-region deployment.
- Redis-backed distributed rate limiting. The current limiter is process-local.

## Quick start with Docker

```bash
cp .env.example .env          # optional for compose; compose has dev defaults
make up                       # Postgres + API on http://localhost:8080
```

Defaults in `deployments/docker-compose.yml`:

- Admin: `admin@example.com` / `admin-password-123` (created only when the users table is empty)
- Database: `postgres://game_platform:game_platform@localhost:5432/game_platform`

Open http://localhost:8080, sign in, and go to **Admin → Games**.

For local Go development:

```bash
createdb game_platform        # or run only the compose Postgres service
export JWT_SECRET=dev-only-change-me-please-32chars
export DATABASE_URL='postgres://game_platform:game_platform@localhost:5432/game_platform?sslmode=disable'
export BOOTSTRAP_ADMIN_EMAIL=admin@example.com
export BOOTSTRAP_ADMIN_PASSWORD=admin-password-123
make run
```

Migrations run automatically at startup.

## Onboard a game (Admin)

1. Build the game's static browser output (for example, `npm run build` with `base: "./"` for Vite so asset paths are relative).
2. Package it into a ZIP bundle:

   ```bash
   make demo-bundle
   # or
   ./scripts/package-game.sh "../Thief Puzzle/dist" thief-puzzle "Thief Puzzle" 1.0.0 landscape
   ```

   The script copies `game-sdk.js` and (for games that do not call `PlatformGameSDK` themselves) `auto-adapter.js` into the bundle, injects them into `index.html`, rewrites root-absolute asset paths to relative ones, and writes `game-manifest.json` at the bundle root. You can validate the ZIP locally with `make check-bundle ZIP=path/to/bundle.zip`.

3. *(Optional)* Add a card screenshot under `web/assets/thumbnails/<slug>.png` (served at `/assets/thumbnails/<slug>.png`), or host an image at an `https://` URL.
4. Sign in at `/login` as an admin (default: `admin@example.com` / `admin-password-123`) and go to **Admin → Games → Register game**:
   - Enter the **Name** and matching **Slug** (e.g., `thief-puzzle`, matching `gameId` in `game-manifest.json`), description, orientation, and **Thumbnail URL** (e.g., `/assets/thumbnails/thief-puzzle.png`).
   - Click **Create draft**.
5. On the game's detail page:
   - Upload the `.zip` bundle under **Versions & bundle**.
   - Configure **Points policy** (enable points and add event mappings such as `game_completed` or `level_completed`, then **Save policy version**).
6. Click **Submit for review**, then **Publish** (and **Preview** if you want to test it before publishing).
7. The game appears on the landing page catalogue (`/`) with its screenshot card and is playable at `/play/<slug>`.

**Vite note:** builds made with the default `base: "/"` can reference absolute asset paths from inside JavaScript, not only `index.html`. Rebuild with `vite build --base=./` (or set `base: "./"`) before packaging. The script only rewrites the entry HTML.

## Game SDK integration

Games include the SDK and talk to the parent player page over `postMessage`. The parent owns the authenticated session and launch token; game code never receives platform or Points Engine credentials and never calls the Points API directly.

```html
<script src="./game-sdk.js"></script>
<script>
  const game = new PlatformGameSDK();

  game.onReady(() => {
    // Show the start screen.
  });

  game.start();
  game.submitScore({ score: 1200, level: 4 });
  game.levelCompleted({ level: 5, score: 1800 });
  game.end({ result: "completed", score: 1800 });
</script>
```

Rules that apply to events:

- `eventId` is generated by the SDK (UUID), `sequence` increases monotonically per session.
- Accepted event types are the standard set plus any custom type enabled by the game's points policy.
- Payloads must be JSON objects under 16 KiB. `score` must be 0–10,000,000; `level` 1–10,000; `durationSeconds` 0–604,800.
- Retries are safe: a repeated `eventId` returns `duplicate: true` without creating a second event or award.
- Duplicate or stale sequences are rejected.

The auto-adapter only emits ready/start/pause/resume/exit. It never guesses scores or completion, per the plan's rule against DOM scraping.

## Points flow

1. Session creation binds user, game, version and the policy that is active at that moment.
2. The player page forwards SDK events with the launch token.
3. The server validates token, session state, event type, sequence, timestamp and payload plausibility.
4. In one transaction it stores the event, applies policy trigger limits (`per_event`, `once_per_session`, max per session) and writes an outbox record.
5. The worker calls the Points Engine with an `Idempotency-Key`.
6. Success → `PROCESSED`; transient failure → retry with exponential backoff + jitter; permanent rejection or exhausted attempts → `DEAD`.
7. Session award status is visible to the player and in the admin outbox view.

The platform never stores a points balance and never calculates points.

### Points Engine adapter contract to confirm

`internal/pointsengine` currently posts this shape to `POINTS_ENGINE_AWARD_PATH` with a Bearer service token and the idempotency key in both `Idempotency-Key` and the body:

```json
{
  "idempotencyKey": "game:<session>:event:<event>",
  "userId": "…",
  "action": "MINI_GAME_COMPLETION",
  "gameId": "…",
  "sessionId": "…",
  "eventId": "…",
  "eventType": "game_completed",
  "occurredAt": "2026-12-06T10:00:00Z"
}
```

Before production, confirm against the real service: authentication scheme, endpoint path, required tenant/source/reference fields, idempotency support, limit enforcement, synchronous vs polling results, duplicate semantics, history/balance endpoints, and timeout/retry expectations. Adjust `HTTPClient` only; the rest of the platform is isolated from the contract.

## Security model and limitations

- A browser-reported score is a **claim**, not proof. Policies can enable plausibility checks (score/level/duration ranges, sequence, session caps), but this is not anti-cheat. Do not attach high-value rewards to client-only results.
- Games are embedded with a configurable sandbox. The default is `allow-scripts allow-pointer-lock allow-downloads` **without** `allow-same-origin`, which gives the game an opaque origin. Games that require `localStorage` will need a looser sandbox; set `GAME_IFRAME_SANDBOX` and, crucially, serve game bundles from a separate origin in production (`GAME_PUBLIC_BASE_URL` + `PLATFORM_ORIGIN`).
- Game assets are public-by-URL; IDs are UUIDs. Authorization for rewards lives in sessions, not in asset access.
- Uploaded bundles are never executed on the API server; only validated and stored.
- Rate limits are in-memory and per-IP. Replace with Redis or an edge limiter for multi-replica deployments.
- Admin actions are audited. Roles: `SUPER_ADMIN`, `GAME_ADMIN`, `GAME_REVIEWER`, `ANALYST` (plus player `USER`).

## Layout

```
game-platform/
├── cmd/api/                  service entrypoint
├── cmd/bundlecheck/          standalone bundle validator
├── internal/
│   ├── auth/                 users, tokens, middleware, roles
│   ├── games/                catalogue, metadata, lifecycle
│   ├── gameversions/         ZIP validation, versions, asset serving
│   ├── sessions/             launch tokens, session lifecycle, history
│   ├── events/               event validation and transactional ingest
│   ├── pointspolicy/         constrained admin policy versions
│   ├── pointsengine/         service-to-service adapter + dev client
│   ├── awards/               outbox repository and retry worker
│   ├── storage/              Store interface and local driver
│   ├── audit/                audit log
│   ├── worker/               background loops
│   ├── http/                 middleware, response envelope, router
│   ├── model/                entities, manifest/policy/lifecycle validation
│   ├── db/                   pool + embedded migration runner
│   └── config/
├── migrations/               SQL schema (embedded)
├── api/openapi.yaml          API contract
├── sdk/javascript/           Game SDK + auto-adapter
├── web/                      catalogue, login, player, admin, preview
├── deployments/              Dockerfile + docker-compose
├── docs/                     game audit + implementation status
└── scripts/                  bundle packaging, smoke test
```

## Phase 0 audit

[`docs/GAME_AUDIT.md`](docs/GAME_AUDIT.md) classifies all ten supplied games and records build/package results. In short: seven are static candidates, three need their own backend (Doodle Jump, Fruit Ninja, Plappy Bird), and Pizza Inc has no discrete completion moment yet. [`docs/IMPLEMENTATION_STATUS.md`](docs/IMPLEMENTATION_STATUS.md) maps the plan phases to what exists and what is still missing.

Validate any bundle before uploading:

```bash
cd game-platform
go run ./cmd/bundlecheck /path/to/game.zip
```

## API

The described contract is in [`api/openapi.yaml`](api/openapi.yaml). Main groups:

- Public: `GET /api/v1/games`, `/games/{slug}`, `/game-categories`
- Auth: `POST /api/v1/auth/register`, `/auth/login`, `GET /me`
- Sessions: `POST /api/v1/game-sessions`, `GET /{id}`, `POST /{id}/complete`, `POST /{id}/events`, `GET /{id}/awards`, `GET /me/game-history`
- Admin: game CRUD and lifecycle, bundle upload/validate, preview sessions, points policy, sessions, events, awards, audit logs

Errors use one envelope:

```json
{ "error": { "code": "bundle_invalid", "message": "…", "details": ["…"] } }
```

## Tests

```bash
make test        # unit tests (manifest, policy, lifecycle, token, ZIP, storage path safety)
make vet
./scripts/smoke-test.sh   # full API flow; requires Docker
```

The smoke test starts a disposable Postgres container, boots the API with a temporary data directory, and verifies: admin bootstrap/login, draft creation, bundle upload, policy creation, review/publish, player signup, session launch, event ingestion, idempotent retry, award processing, completion/history, and authorization/validation failures.
