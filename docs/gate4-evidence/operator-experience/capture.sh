#!/usr/bin/env bash
# Reproducible Gate 4 operator experience evidence capture.
#
# Usage (from any directory):
#   docs/gate4-evidence/operator-experience/capture.sh
#
# Writes raw command output under docs/gate2-evidence/adk-sessions/.
# No network access or real credentials are used: tokens/secrets are local
# fixtures and sentinel values; all provider calls go to deterministic
# in-process mock connectors from the tests.
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../../.." && pwd)"
cd "$root"
out="docs/gate4-evidence/operator-experience"
mkdir -p "$out"

{
	echo "Captured: $(date -u +%Y-%m-%dT%H:%M:%SZ)"
	echo "Host: $(uname -srm)"
	echo "Repository: $(pwd)"
	echo "Commit: $(git rev-parse HEAD)"
	echo "Branch: $(git branch --show-current)"
	echo "Go version: $(go version)"
	echo "GOOS: $(go env GOOS)"
	echo "GOARCH: $(go env GOARCH)"
	echo "CGO_ENABLED: $(go env CGO_ENABLED)"
	echo "GOTOOLCHAIN: $(go env GOTOOLCHAIN)"
} >"$out/environment.txt"

run_logged() {
	local label="$1"
	local logfile="$2"
	shift 2
	local status
	echo "$ $*" >>"$out/commands.txt"
	set +e
	"$@" >"$out/$logfile" 2>&1
	status=$?
	set -e
	echo "exit code: $status" >>"$out/commands.txt"
	echo >>"$out/commands.txt"
	if [[ "$status" -ne 0 ]]; then
		echo "capture: $label failed with exit code $status; see $out/$logfile" >&2
		cat "$out/$logfile" >&2
		exit "$status"
	fi
}

: >"$out/commands.txt"

run_logged "session matrix tests" "matrix-output.txt" \
	go test -tags no_default_driver -count=1 -v ./...

run_logged "formatting" "formatting.txt" \
	sh -c 'test -z "$(gofmt -l .)"'
run_logged "module verify" "module-verify.txt" \
	go mod verify
run_logged "dependency guard" "dependency-guard.txt" \
	./scripts/check-dependencies.sh gate2
run_logged "module versions" "module-versions.txt" \
	bash -c 'go list -m all'
run_logged "vet" "vet.txt" \
	go vet -tags no_default_driver ./...
run_logged "unit tests" "unit-tests.txt" \
	go test -tags no_default_driver -count=1 ./...
run_logged "race tests" "race-tests.txt" \
	go test -tags no_default_driver -race -count=1 ./...

# Cross-builds (CGO-free, including internal packages). Non-native binaries
# are compiled only; native runtime is linux/amd64.
: >"$out/cross-build.txt"
{
	echo "Go version: $(go version)"
	echo "All builds use CGO_ENABLED=0. Compilation only; non-native runtime not executed."
	echo
} >>"$out/cross-build.txt"
for target in linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64; do
	goos="${target%/*}"
	goarch="${target#*/}"
	binary="/tmp/agenrail-gate4-${goos}-${goarch}"
	rm -f "$binary"
	echo "$ CGO_ENABLED=0 GOOS=$goos GOARCH=$goarch go build -tags no_default_driver -o $binary ./cmd/agenrail && CGO_ENABLED=0 GOOS=$goos GOARCH=$goarch go build -tags no_default_driver ./internal/..." >>"$out/commands.txt"
	if CGO_ENABLED=0 GOOS="$goos" GOARCH="$goarch" go build -tags no_default_driver -o "$binary" ./cmd/agenrail >>"$out/cross-build.txt" 2>&1 &&
		CGO_ENABLED=0 GOOS="$goos" GOARCH="$goarch" go build -tags no_default_driver ./internal/... >>"$out/cross-build.txt" 2>&1; then
		echo "${target}: PASS ($(stat -c%s "$binary" 2>/dev/null || wc -c <"$binary") bytes)" >>"$out/cross-build.txt"
		echo "exit code: 0" >>"$out/commands.txt"
	else
		echo "${target}: FAIL" >>"$out/cross-build.txt"
		echo "exit code: non-zero" >>"$out/commands.txt"
		echo "capture: cross-build failed for ${target}; see $out/cross-build.txt" >&2
		exit 1
	fi
	echo >>"$out/commands.txt"
done

if command -v pnpm >/dev/null 2>&1; then
	if [[ -d web/node_modules ]]; then
		run_logged "frontend check" "frontend-check.txt" \
			sh -c 'cd web && pnpm run check'
		run_logged "frontend unit tests" "frontend-test.txt" \
			sh -c 'cd web && pnpm run test'
		run_logged "frontend build" "frontend-build.txt" \
			sh -c 'cd web && pnpm run build'
		run_logged "frontend dist diff" "frontend-dist-diff.txt" \
			git diff --exit-code -- web/dist
	else
		echo "frontend: skipped (web/node_modules not installed)" >>"$out/commands.txt"
	fi
else
	echo "frontend: skipped (pnpm unavailable)" >>"$out/commands.txt"
fi

echo "capture: complete; evidence written to $out"
