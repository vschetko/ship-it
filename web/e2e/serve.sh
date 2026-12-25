#!/usr/bin/env bash
# Builds the frontend into the server binary, as the Dockerfile does, and runs it
# (playwright.config.ts starts this; PORT and LEVELS_DIR come from there).
set -euo pipefail
cd "$(dirname "$0")/.."
npm run build
embed=../server/internal/webui/dist # git-ignored build output, except .gitkeep
rm -rf "$embed/assets"
cp -R dist/. "$embed/"
bin=$(mktemp -d)/server
(cd ../server && go build -o "$bin" ./cmd/server)
exec "$bin"
