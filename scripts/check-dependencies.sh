#!/usr/bin/env bash
# Dependency guard for Agenrail's approved pins (ADR-0001).
#
# Usage:
#   scripts/check-dependencies.sh gate1   # Gate 1: PocketBase only
#   scripts/check-dependencies.sh gate2   # Gate 2+: approved integration deps
#
# The gate mode is explicit so adding a Gate 2 module is a reviewed change to
# this script rather than an accidental transitive dependency.
set -euo pipefail

mode="${1:-gate1}"
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$root"

modules="$(go list -m all)"
failed=0

version_of() {
	local path="$1"
	awk -v p="$path" '$1 == p { print $2; exit }' <<<"$modules"
}

require_version() {
	local path="$1" want="$2" got
	got="$(version_of "$path")"
	if [[ "$got" != "$want" ]]; then
		echo "dependency guard: $path version = '${got:-<absent>}', want '$want'" >&2
		failed=1
	fi
}

require_exact_if_present() {
	local path="$1" want="$2" got
	got="$(version_of "$path")"
	if [[ -n "$got" && "$got" != "$want" ]]; then
		echo "dependency guard: $path version = '$got', want '$want'" >&2
		failed=1
	fi
}

require_absent() {
	local path="$1"
	if [[ -n "$(version_of "$path")" ]]; then
		echo "dependency guard: $path is not allowed in $mode" >&2
		failed=1
	fi
}

require_go_mod_line() {
	local want="$1"
	if ! grep -qxF "$want" go.mod; then
		echo "dependency guard: go.mod missing required line '$want'" >&2
		failed=1
	fi
}

require_go_mod_line "go 1.27.3"
require_go_mod_line "toolchain go1.27.5"

require_version "github.com/pocketbase/pocketbase" "v0.40.6"

case "$mode" in
gate1)
	require_absent "google.golang.org/adk/v2"
	require_absent "github.com/ncruces/go-sqlite3"
	require_absent "github.com/asg017/sqlite-vec-go-bindings"
	require_absent "github.com/glebarez/sqlite"
	require_absent "gorm.io/gorm"
	;;
gate2)
	# Gate 2 tasks add dependencies progressively. The G2-1 same-DB
	# ncruces/sqlite-vec path is enabled, so both required exact pins are
	# enforced. Later tasks (G2-2 ADK/glebarez/gorm) may add more; every
	# approved module that is present must resolve to its exact pin.
	require_version "github.com/ncruces/go-sqlite3" "v0.19.0"
	require_version "github.com/asg017/sqlite-vec-go-bindings" "v0.1.7-alpha.2"
	require_exact_if_present "google.golang.org/adk/v2" "v2.11.0"
	require_exact_if_present "github.com/glebarez/sqlite" "v1.11.0"
	require_exact_if_present "gorm.io/gorm" "v1.31.2"
	;;
*)
	echo "usage: $0 [gate1|gate2]" >&2
	exit 2
	;;
esac

if [[ "$failed" -ne 0 ]]; then
	exit 1
fi
echo "dependency guard: $mode pins OK"
