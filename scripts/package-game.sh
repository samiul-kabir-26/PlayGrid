#!/usr/bin/env bash
# Package an already-built browser game as a platform bundle.
#
# Usage:
#   scripts/package-game.sh <dist-dir> <slug> <display-name> <version> [orientation] [output.zip]
#
# The dist directory must contain index.html at its root. The script copies the
# Platform Game SDK into the bundle and injects it into the entry document. If
# the game does not reference PlatformGameSDK itself, the lifecycle auto-adapter
# is injected as well; that adapter reports ready/start/exit but never guesses a
# score.
set -euo pipefail

if [ "$#" -lt 4 ]; then
  echo "usage: $0 <dist-dir> <slug> <name> <version> [orientation] [output.zip]" >&2
  exit 2
fi

SRC=$1
SLUG=$2
NAME=$3
VERSION=$4
ORIENTATION=${5:-either}
OUT=${6:-"$SLUG-$VERSION.zip"}
ROOT="$(cd "$(dirname "$0")/.." && pwd)"

if [ ! -d "$SRC" ]; then
  echo "error: dist directory not found: $SRC" >&2
  exit 1
fi
if [ ! -f "$SRC/index.html" ]; then
  echo "error: $SRC/index.html is required (the manifest entry must be at the bundle root)" >&2
  exit 1
fi
case "$ORIENTATION" in
  portrait|landscape|either) ;;
  *) echo "error: orientation must be portrait, landscape or either" >&2; exit 1 ;;
esac

STAGE="$(mktemp -d)"
trap 'rm -rf "$STAGE"' EXIT
cp -R "$SRC"/. "$STAGE"/
rm -f "$STAGE/game-manifest.json"

cp "$ROOT/sdk/javascript/game-sdk.js" "$STAGE/game-sdk.js"
ADAPTER=0
if ! grep -q "PlatformGameSDK" "$STAGE/index.html"; then
  cp "$ROOT/sdk/javascript/auto-adapter.js" "$STAGE/auto-adapter.js"
  ADAPTER=1
fi

# Vite and some bundlers emit root-absolute asset paths. Relative paths are
# required because bundles are served from /game-assets/<game>/<version>/.
sed -i -E 's#(src|href)="/#\1="./#g' "$STAGE/index.html"

node - "$STAGE/index.html" "$ADAPTER" <<'NODE'
const fs = require("fs");
const [file, adapter] = process.argv.slice(2);
let html = fs.readFileSync(file, "utf8");
const tags = ['<script src="./game-sdk.js"></script>'];
if (adapter === "1") tags.push('<script src="./auto-adapter.js"></script>');
const block = tags.join("\n    ");
if (/<\/body>/i.test(html)) html = html.replace(/<\/body>/i, "    " + block + "\n  </body>");
else html += "\n" + block + "\n";
fs.writeFileSync(file, html);
NODE

cat > "$STAGE/game-manifest.json" <<EOF
{
  "manifestVersion": 1,
  "gameId": "$SLUG",
  "version": "$VERSION",
  "name": "$NAME",
  "entry": "index.html",
  "orientation": "$ORIENTATION",
  "integrationSdk": "1",
  "capabilities": ["score", "game-over", "pause"]
}
EOF

mkdir -p "$(dirname "$OUT")"
OUT_ABS="$(cd "$(dirname "$OUT")" && pwd)/$(basename "$OUT")"
rm -f "$OUT_ABS"
if command -v zip >/dev/null 2>&1; then
  (cd "$STAGE" && zip -qr "$OUT_ABS" .)
else
  python3 - "$STAGE" "$OUT_ABS" <<'PY'
import os, sys, zipfile
stage, out = sys.argv[1], sys.argv[2]
with zipfile.ZipFile(out, "w", zipfile.ZIP_DEFLATED) as z:
    for root, _, files in os.walk(stage):
        for name in files:
            full = os.path.join(root, name)
            z.write(full, os.path.relpath(full, stage))
PY
fi
echo "wrote $OUT ($(wc -c < "$OUT") bytes)"
