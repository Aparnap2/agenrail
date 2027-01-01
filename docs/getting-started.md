# Getting started

> **Status:** Gate 1 application bootstrap is complete, merged as PR #1 (`c975e9f`), and tagged `v0.1.0-gate1`. Gate 2 architecture-critical integration has an execution plan only ([Gate 2 execution plan](gate2-execution-plan.md)) and has not started; Gate 3 security-sensitive product features remain blocked by Gate 2. The current binary exposes only `/health`, `/api/agenrail/v1/version`, and an embedded placeholder UI. Do not store real client credentials in this build.

## Prerequisites

- Go **1.27.5** for Gate 1/CI/release builds (`go.mod` declares `go 1.27.3` + `toolchain go1.27.5`; PocketBase v0.40.6 security floor is 1.27.3).
- Node.js 22+ and pnpm **12.11.2** for rebuilding the Svelte frontend only. A clean checkout builds with Go alone because `web/dist/` is committed and embedded.
- Git.
- Linux, macOS, or Windows. No C compiler is required; the default SQLite driver is pure Go.

## Current local workflow (Gate 1)

```bash
git clone https://github.com/Aparnap2/agenrail.git
cd agenrail

go build -tags no_default_driver -o bin/agenrail ./cmd/agenrail
./bin/agenrail version

AGENRAIL_DATA_DIR=./agenrail_data AGENRAIL_LISTEN_ADDR=127.0.0.1:8090 ./bin/agenrail serve
```

In another terminal:

```bash
curl http://127.0.0.1:8090/health
curl http://127.0.0.1:8090/api/agenrail/v1/version
```

Open `http://127.0.0.1:8090/` for the embedded Svelte placeholder. PocketBase's admin UI (`/_/`), installer, default `/api/*` routes, and default PocketBase CLI commands are intentionally unavailable.

Stop the process with `Ctrl+C` (or `SIGTERM`) for a graceful shutdown. Application data is stored in `AGENRAIL_DATA_DIR` and survives restarts.

## Configuration (Gate 1)

| Variable | Default | Notes |
|---|---|---|
| `AGENRAIL_DATA_DIR` | `./agenrail_data` | Data directory (`data.db`, `auxiliary.db`) |
| `AGENRAIL_LISTEN_ADDR` | `127.0.0.1:8090` | HTTP `host:port`; keep loopback unless intentionally exposing it |
| `AGENRAIL_LOG_LEVEL` | `info` | `debug`, `info`, `warn`, or `error` |

Invalid configuration exits with code `2` and names the offending variable without printing secrets. `AGENRAIL_MASTER_KEY`, `AGENRAIL_BACKUP_DIR`, and `AGENRAIL_PUBLIC_URL` are reserved for later slices and are not read in Gate 1. See [Configuration](configuration.md).

## Rebuilding the frontend

Run only when changing files under `web/`:

```bash
cd web
pnpm install --frozen-lockfile
pnpm run check
pnpm run build
cd ..
```

The build writes `web/dist/`, which is committed and embedded by `web/embed.go` via `//go:embed`. Commit the updated `web/dist/` alongside frontend source changes. CI rebuilds the bundle and fails if `web/dist/` is stale.

## Local quality gates

```bash
go mod verify
./scripts/check-dependencies.sh gate1
test -z "$(gofmt -l .)"
go vet ./...
go test ./...
go test -race ./...

for target in "linux amd64" "linux arm64" "darwin amd64" "darwin arm64" "windows amd64"; do
  set -- $target
  CGO_ENABLED=0 GOOS="$1" GOARCH="$2" go build -tags no_default_driver -o "/tmp/agenrail-$1-$2" ./cmd/agenrail
done
```

CI in `.github/workflows/ci.yml` runs these pinned to Go 1.27.5 plus the frontend check/build and committed-asset diff check.

## First boot (target experience, later gates)

The following steps are planned for Gates 2 and 3 and are not available in Gate 1:

1. Start the binary with a writable application data directory.
2. Complete the one-time owner setup.
3. Choose the workspace default currency.
4. Back up the generated master key outside the application data directory.
5. Create a client from a versioned blueprint.
6. Create a scoped agent token and configure only the required connector slots.
7. Test a low-risk tool before enabling high-impact actions.

## Development agent debugger

The planned `agenrail dev-agent` command will start ADK's development interface bound to localhost. It is for local development only and must never be exposed through the production `serve` command. It is not implemented in Gate 1.

## Before using real client credentials

Gate 1 does not implement the vault, auth, gateway, approvals, or tenant isolation. Do not use it with real client credentials.

Once those slices land:

- Read the [Security model](security-model.md).
- Verify the master-key backup and restore procedure.
- Confirm tenant-isolation tests pass.
- Confirm only approved connectors are reachable.
- Review the [Operations guide](operations.md).
