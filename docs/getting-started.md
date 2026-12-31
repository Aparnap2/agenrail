# Getting started

> **Status:** This is the planned developer guide for the pre-release implementation. Commands and interfaces below are target conventions, not a claim that a public binary is already available.

## Prerequisites

- Go **1.27.5** for Gate 1/release builds (`go.mod` declares `go 1.27.3` + `toolchain go1.27.5`; PocketBase v0.40.6 security floor is 1.27.3).
- Node.js and npm for building the Svelte frontend only.
- Git.
- A supported local development environment (Linux, macOS, or Windows).

Do not guess the Go version from a blog post. The pinned ADK module's `go.mod` and passing CI matrix are authoritative.

## Intended local workflow

```bash
# Clone the repository after the source repository has been published.
git clone <agenrail-repository-url>
cd agenrail

# Install frontend dependencies and build the production bundle.
cd web
npm ci
npm run check
npm run build
cd ..

# Run Go tests and build the executable.
go test ./...
go build ./cmd/agenrail

# Start the local application (target CLI command).
./agenrail serve
```

The Go executable should serve the embedded production frontend. Node.js must not be required on the target server.

## First boot (target experience)

1. Start the binary with a writable application data directory.
2. Complete the one-time owner setup.
3. Choose the workspace default currency.
4. Back up the generated master key outside the application data directory.
5. Create a client from a versioned blueprint.
6. Create a scoped agent token and configure only the required connector slots.
7. Test a low-risk tool before enabling high-impact actions.

## Development agent debugger

The planned `agenrail dev-agent` command starts ADK's development interface bound to localhost. It is for local development only and must not be exposed through the production `serve` command.

## Before using real client credentials

- Read the [Security model](security-model.md).
- Verify the master-key backup and restore procedure.
- Confirm tenant-isolation tests pass.
- Confirm only approved connectors are reachable.
- Review the [Operations guide](operations.md).
