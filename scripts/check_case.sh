#!/bin/sh
# SPDX-License-Identifier: Apache-2.0
#
# Fails when two tracked paths differ only in letter case. macOS and Windows
# file systems treat such paths as the same file, so a clone there breaks even
# when Linux CI passes. TypeScript and JavaScript imports leave out the file
# extension, so Repos.tsx and repos.ts clash too.
#
# Usage: sh scripts/check_case.sh [path...]   (default: every file git tracks)
set -eu

list() {
	if [ "$#" -gt 0 ]; then printf '%s\n' "$@"; else git ls-files; fi
}

list "$@" | awk '
function check(name, key) {
	key = tolower(name)
	if (key in seen && seen[key] != name) {
		printf "case clash: %s and %s\n", seen[key], name
		bad = 1
	}
	if (!(key in seen)) seen[key] = name
}
{
	# Every parent folder, so Docs/a and docs/b clash as well.
	path = $0
	n = split(path, parts, "/")
	dir = ""
	for (i = 1; i < n; i++) {
		dir = dir parts[i] "/"
		check(dir)
	}
	# The import name: the path without a JS or TS extension.
	stem = path
	sub(/\.(ts|tsx|mts|cts|js|jsx|mjs|cjs)$/, "", stem)
	check(stem)
}
END {
	if (bad) {
		print "Rename one side of each pair so the names differ by more than case."
		exit 1
	}
}'
