#!/usr/bin/env bash
# Reproducible G2-1 SQLite/vector-store evidence capture.
#
# Usage (from any directory):
#   docs/gate2-evidence/sqlite-vector/capture.sh
#
# Writes raw command output under docs/gate2-evidence/sqlite-vector/.
# No network access, real credentials, or external providers are used.
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../../.." && pwd)"
cd "$root"
out="docs/gate2-evidence/sqlite-vector"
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
	echo "Node: $(node --version 2>/dev/null || echo unavailable)"
	echo "pnpm: $(pnpm --version 2>/dev/null || echo unavailable)"
} >"$out/environment.txt"

# Record the exact commands and exit statuses produced by this capture.
run_logged() {
	local label="$1"
	local logfile="$2"
	shift 2
	local status
	{
		echo "$ $*"
	} | tee -a "$out/commands.txt" >/dev/null
	set +e
	"$@" >"$out/$logfile" 2>&1
	status=$?
	set -e
	{
		echo "exit code: $status"
		echo
	} | tee -a "$out/commands.txt" >/dev/null
	if [[ "$status" -ne 0 ]]; then
		echo "capture: $label failed with exit code $status; see $out/$logfile" >&2
		cat "$out/$logfile" >&2
		exit "$status"
	fi
}

: >"$out/commands.txt"

run_logged "matrix tests" "matrix-output.txt" \
	go test -count=1 -v ./internal/vectors ./internal/vectors/sqlitevec ./internal/vectors/gate2

run_logged "benchmarks" "benchmark-output.txt" \
	go test -run '^$' -bench 'BenchmarkA15' -benchmem -benchtime=50x -count=3 ./internal/vectors/gate2

# A14: CGO-free builds for every supported target, including the experiment
# packages under internal/vectors. Non-native binaries are compiled only.
: >"$out/cross-build.txt"
{
	echo "Go version: $(go version)"
	echo "All builds use CGO_ENABLED=0. Compilation only; non-native runtime not executed."
	echo
} >>"$out/cross-build.txt"
for target in linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64; do
	goos="${target%/*}"
	goarch="${target#*/}"
	binary="/tmp/agenrail-gate2-${goos}-${goarch}"
	rm -f "$binary"
	echo "$ CGO_ENABLED=0 GOOS=$goos GOARCH=$goarch go build -o $binary ./cmd/agenrail && CGO_ENABLED=0 GOOS=$goos GOARCH=$goarch go build ./internal/..." >>"$out/commands.txt"
	if CGO_ENABLED=0 GOOS="$goos" GOARCH="$goarch" go build -o "$binary" ./cmd/agenrail >>"$out/cross-build.txt" 2>&1 &&
		CGO_ENABLED=0 GOOS="$goos" GOARCH="$goarch" go build ./internal/... >>"$out/cross-build.txt" 2>&1; then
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

# Gate 1 quality gates for the Go module (frontend separately below).
run_logged "formatting" "formatting.txt" \
	sh -c 'test -z "$(gofmt -l .)"'
run_logged "module verify" "module-verify.txt" \
	go mod verify
run_logged "dependency guard" "dependency-guard.txt" \
	./scripts/check-dependencies.sh gate2
run_logged "module versions" "module-versions.txt" \
	bash -c 'go list -m all'
run_logged "vet" "vet.txt" \
	go vet ./...
run_logged "unit tests" "unit-tests.txt" \
	go test -count=1 ./...
run_logged "race tests" "race-tests.txt" \
	go test -race -count=1 ./...

if command -v pnpm >/dev/null 2>&1; then
	if [[ -d web/node_modules ]]; then
		run_logged "frontend check" "frontend-check.txt" \
			sh -c 'cd web && pnpm run check'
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
