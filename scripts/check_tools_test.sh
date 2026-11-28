#!/bin/sh
# SPDX-License-Identifier: Apache-2.0
#
# Tests for check_tools.sh. Fake go, node, pnpm and corepack commands stand in
# for the real ones. Run: make test-scripts
set -eu

script=$(cd "$(dirname "$0")" && pwd)/check_tools.sh
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

fake() { printf '#!/bin/sh\necho %s\n' "$2" >"$work/$1"; chmod +x "$work/$1"; }
fake go-new go9.99.0
fake go-old go1.1.0
fake node-new v99.0.0
fake node-old v18.20.0
fake pnpm 10.28.0
fake corepack 0.34.0
none=$work/none

failed=0
expect() {
	want=$1 text=$2 name=$3; shift 3
	if env "$@" sh "$script" >"$work/out" 2>&1; then got=ok; else got=fail; fi
	if [ "$got" = "$want" ] && grep -Fq "$text" "$work/out"; then
		printf 'ok   %s\n' "$name"
	else
		printf 'FAIL %s (want %s with "%s", got %s)\n' "$name" "$want" "$text" "$got"
		cat "$work/out"
		failed=1
	fi
}

ok="GO=$work/go-new NODE=$work/node-new PNPM=$work/pnpm COREPACK=$work/corepack"
# shellcheck disable=SC2086 # split the variable assignments on purpose
{
	expect ok "are ready" "all tools present" $ok
	expect fail "corepack enable" "missing pnpm suggests corepack enable" $ok PNPM="$none"
	expect fail "npm install -g corepack" "missing corepack suggests installing it" $ok PNPM="$none" COREPACK="$none"
	expect fail "missing: Go" "missing Go" $ok GO="$none"
	expect fail "too old: Go 1.1.0" "old Go" $ok GO="$work/go-old"
	expect fail "missing: Node" "missing Node" $ok NODE="$none"
	expect fail "too old: Node 18.20.0" "old Node" $ok NODE="$work/node-old"
}

exit "$failed"
