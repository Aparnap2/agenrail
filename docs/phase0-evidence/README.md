# Phase 0 spike evidence

Captured 2026-12-31 during the Phase 0 compatibility spikes. This directory contains the source, module files (`go.mod`/`go.sum`), captured outputs, environment details, and reproduction commands for the claims in [`../architecture-validation.md`](../architecture-validation.md) and the ADRs under [`../architecture-decisions/`](../architecture-decisions/).

## Environment

See [`outputs/environment.txt`](outputs/environment.txt). Summary:

- Host: Linux x86_64 (`linux/amd64`)
- Go: `go1.27.5 linux/amd64` at `/home/aparna/.local/bin/go` (`GOROOT=/home/aparna/.local/go1.27.5`)
- Node: `v22.20.0`, pnpm: `12.11.2`
- Git: `2.43.0`
- `CGO_ENABLED=1` for native runs; all cross-builds used `CGO_ENABLED=0`.

## Layout

```text
spikes/
  pb-spike/       PocketBase v0.40.6 embedded with default SQLite driver
  adk-spike/      Google ADK Go v2.11.0 + function tool + persistent session
  vec-spike/      ncruces/go-sqlite3 v0.19.0 + sqlite-vec bindings
  pb-ncruces/     PocketBase DBConnect using ncruces + sqlite-vec
  combined/       Module importing PocketBase + ADK + ncruces + sqlite-vec
outputs/
  environment.txt
  dependency-versions.txt
  adk-spike.txt
  vec-spike.txt
  pb-spike-smoke.txt
  pb-ncruces-smoke.txt
  ncruces-version-matrix.txt
  cross-compile.txt
```

Each spike directory is self-contained and has its own `go.mod`/`go.sum`. No binaries, databases, logs, or downloaded toolchains are committed.

## Reproduction

Run from `docs/phase0-evidence`.

### Environment and resolved module versions

```bash
cat outputs/environment.txt
cat outputs/dependency-versions.txt
# Re-resolve:
(cd spikes/pb-spike && go list -m all | grep -E '^(github.com/pocketbase/pocketbase|modernc.org/sqlite|github.com/pocketbase/dbx) ')
(cd spikes/adk-spike && go list -m all | grep -E '^(google.golang.org/adk/v2|google.golang.org/genai|github.com/glebarez/sqlite|gorm.io/gorm) ')
(cd spikes/vec-spike && go list -m all | grep -E '^(github.com/asg017/sqlite-vec-go-bindings|github.com/ncruces/go-sqlite3) ')
```

### Executable spikes

```bash
# ADK agent + tool + persisted session reopen
(cd spikes/adk-spike && go run .)

# sqlite-vec KNN query
(cd spikes/vec-spike && go run .)
```

### PocketBase smoke tests (start, HTTP, restart persistence)

```bash
# Default driver
(cd spikes/pb-spike && go build -o /tmp/pb-spike .)
/tmp/pb-spike serve --http=127.0.0.1:18110 --dir=/tmp/pb-spike-data

# ncruces + sqlite-vec driver
(cd spikes/pb-ncruces && go build -o /tmp/pb-ncruces .)
/tmp/pb-ncruces serve --http=127.0.0.1:18111 --dir=/tmp/pb-ncruces-data
```

Use `outputs/pb-spike-smoke.txt` and `outputs/pb-ncruces-smoke.txt` for the exact captured requests and assertions (including concurrent writes/reads, backup archive contents, and restart checks).

### Cross-compilation (compile-only)

See `outputs/cross-compile.txt`. It was produced with:

```bash
for sp in pb-spike adk-spike vec-spike pb-ncruces combined; do
  for target in "linux amd64" "linux arm64" "darwin amd64" "darwin arm64" "windows amd64"; do
    set -- $target
    (cd "spikes/$sp" && CGO_ENABLED=0 GOOS=$1 GOARCH=$2 go build -o /tmp/build-check .)
  done
done
```

**Caveat:** this is compilation only. Non-native runtime portability was not tested.

## Scope and caveats

- These are Phase 0 spikes, not production code. They intentionally log to stdout/stderr and contain minimal error handling.
- `pb-ncruces` proves a working basic path; it does **not** prove connection-pool-wide vector registration or per-connection pragmas. The full Gate 2 matrix is listed in [`../architecture-validation.md`](../architecture-validation.md) §5.1.
- `adk-spike` proves session/event persistence across reopen only; it does **not** prove agent-run recovery or durable approvals (ADR-0003/ADR-0004).
- Exact dependency pins and known incompatible versions are recorded in `../architecture-decisions/0001-dependency-pins.md` and `outputs/ncruces-version-matrix.txt`.
