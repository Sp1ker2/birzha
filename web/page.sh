#!/bin/sh
# Builds the browser version into web/dist/page/browser. It needs Go and npm ci.
set -eu
cd "$(dirname "$0")"
built=src/page/built
mkdir -p $built
(cd ../exchange && GOOS=js GOARCH=wasm go build -trimpath -ldflags "-s -w" -o ../web/$built/exchange.wasm ./cmd/page)
gzip -9 -n -c $built/exchange.wasm >$built/exchange.bin
cp -f "$(cd ../exchange && go env GOROOT)/lib/wasm/wasm_exec.js" $built/
${NG:-npx ng} build --configuration page
cp dist/page/browser/index.html dist/page/browser/404.html # any address opens the exchange
