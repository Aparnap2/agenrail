#!/usr/bin/env bash
# Release build: CGO-free binaries for all supported targets (tagged, ADR-0006)
# plus SHA-256 checksums. Usage: scripts/release.sh [output-dir]
set -euo pipefail
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$root"
out="${1:-dist-release}"
mkdir -p "$out"
export CGO_ENABLED=0
for target in linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64; do
	goos="${target%/*}"
	goarch="${target#*/}"
	binary="$out/agenrail-${goos}-${goarch}"
	if [[ "$goos" == "windows" ]]; then
		binary="${binary}.exe"
	fi
	echo "building $target -> $binary"
	GOOS="$goos" GOARCH="$goarch" go build -tags no_default_driver -trimpath -ldflags="-s -w" -o "$binary" ./cmd/agenrail
done
(cd "$out" && sha256sum agenrail-* > SHA256SUMS.txt)
echo "release artifacts in $out:"
ls -la "$out"
