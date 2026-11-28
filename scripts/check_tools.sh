#!/bin/sh
# SPDX-License-Identifier: Apache-2.0
#
# Checks for the tools a Tessaly build needs and prints a fix for each one
# that is missing or too old. make setup runs it first.
#
# GO, NODE, PNPM and COREPACK name the commands to check, for tests.
set -eu

GO=${GO:-go}
NODE=${NODE:-node}
PNPM=${PNPM:-pnpm}
COREPACK=${COREPACK:-corepack}

root=$(cd "$(dirname "$0")/.." && pwd)
# The Go version comes from go.mod. Node 20 matches "engines" in web/package.json.
go_min=$(awk '$1 == "go" { print $2; exit }' "$root/go.mod")
node_min=20

failed=0
missing() { printf 'missing: %s\n  fix: %s\n' "$1" "$2"; failed=1; }
too_old() { printf 'too old: %s %s, need %s or newer\n  fix: %s\n' "$1" "$2" "$3" "$4"; failed=1; }

# at_least HAVE WANT: true when version HAVE >= WANT (major.minor only).
at_least() {
	awk -v h="$1" -v w="$2" 'BEGIN {
		split(h, a, "."); split(w, b, ".")
		if (a[1] + 0 != b[1] + 0) exit !(a[1] + 0 > b[1] + 0)
		exit !(a[2] + 0 >= b[2] + 0)
	}'
}

if ! command -v "$GO" >/dev/null 2>&1; then
	missing "Go $go_min or newer" "install it from https://go.dev/dl/ (macOS: brew install go)"
else
	have=$("$GO" env GOVERSION 2>/dev/null | sed 's/^go//')
	if ! at_least "$have" "$go_min"; then
		too_old Go "$have" "$go_min" "install a newer Go from https://go.dev/dl/ (macOS: brew upgrade go)"
	fi
fi

if ! command -v "$NODE" >/dev/null 2>&1; then
	missing "Node $node_min or newer" "install it from https://nodejs.org/ (macOS: brew install node)"
else
	have=$("$NODE" --version 2>/dev/null | sed 's/^v//')
	if ! at_least "$have" "$node_min"; then
		too_old Node "$have" "$node_min" "install a newer Node from https://nodejs.org/"
	fi
fi

# pnpm comes from Corepack, which ships with Node and installs the exact
# version that web/package.json pins.
if ! command -v "$PNPM" >/dev/null 2>&1; then
	if command -v "$COREPACK" >/dev/null 2>&1; then
		missing pnpm "run: corepack enable"
	else
		missing pnpm "run: npm install -g corepack && corepack enable"
	fi
fi

if [ "$failed" -ne 0 ]; then
	echo "Fix the tools above, then run make setup again."
	exit 1
fi
echo "Go, Node and pnpm are ready."
