#!/bin/sh
# SPDX-License-Identifier: Apache-2.0
#
# Tests for check_case.sh. Run: make test-scripts
set -eu

script=$(cd "$(dirname "$0")" && pwd)/check_case.sh
out=$(mktemp)
trap 'rm -f "$out"' EXIT

failed=0
expect() {
	want=$1 name=$2; shift 2
	if sh "$script" "$@" >"$out" 2>&1; then got=ok; else got=fail; fi
	if [ "$got" = "$want" ]; then
		printf 'ok   %s\n' "$name"
	else
		printf 'FAIL %s (want %s, got %s)\n' "$name" "$want" "$got"
		cat "$out"
		failed=1
	fi
}

expect ok "distinct names pass" web/src/Repos.tsx web/src/reposApi.ts README.md
expect ok "same stem, same case passes" web/src/api.ts web/src/api.test.ts
expect ok "same name in other folders passes" a/x.go b/X.go
expect fail "files differing in case fail" README.md readme.md
expect fail "TS imports differing in case fail" web/src/Repos.tsx web/src/repos.ts
expect fail "test files differing in case fail" web/src/Ship.test.tsx web/src/ship.test.ts
expect fail "folders differing in case fail" Docs/a.md docs/b.md

# The real repository must pass.
expect ok "this repository passes"

exit "$failed"
