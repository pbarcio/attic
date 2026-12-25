#!/bin/sh
# Builds web/vendor from the versions in package-lock.json. Needs Docker, nothing else.
cd "$(dirname "$0")" || exit 1
docker run --rm -v "$PWD":/in:ro -v "$PWD/../../web/vendor":/out node:22-alpine sh -c 'mkdir /w && cp /in/package*.json /in/*.js /in/*.mjs /w && cd /w && npm ci --no-audit --no-fund --ignore-scripts >/dev/null && node node_modules/esbuild/install.js && node build.mjs /out'
