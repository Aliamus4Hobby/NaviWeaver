#!/usr/bin/env bash
set -euo pipefail

if ! command -v tinygo >/dev/null 2>&1; then
  echo "[!] Error: tinygo is required to build Navidrome Wasm plugins."
  echo "    Install TinyGo from https://tinygo.org/getting-started/install/"
  exit 1
fi

echo "[*] Ensuring Navidrome Go PDK dependencies are present..."
go get github.com/extism/go-pdk@latest github.com/navidrome/navidrome/plugins/pdk/go@latest
go mod tidy

# Use Go 1.25 toolchain if the system Go is newer than what TinyGo supports (1.19–1.25).
GO_MINOR="$(go env GOVERSION | sed -E 's/^go1\.([0-9]+).*/\1/')"
if [[ "${GO_MINOR}" -gt 25 ]]; then
  echo "[*] System Go is $(go env GOVERSION); fetching/using Go 1.25 toolchain for TinyGo..."
  GO125_ROOT="$(GOTOOLCHAIN=go1.25.0+auto go env GOROOT)"
  export GOROOT="${GO125_ROOT}"
  export PATH="${GO125_ROOT}/bin:${PATH}"
  echo "[*] Using $(go version) at ${GOROOT}"
fi

echo "[*] Compiling NaviWeaver to Wasm (wasip1, c-shared) with TinyGo..."
tinygo build -o plugin.wasm -target wasip1 -buildmode=c-shared .

echo "[*] Packaging NaviWeaver.ndp..."
rm -f NaviWeaver.ndp
zip -j NaviWeaver.ndp manifest.json plugin.wasm

echo "[✓] Done! Built NaviWeaver.ndp successfully."
