#!/bin/sh
# SPDX-License-Identifier: Apache-2.0
#
# Install tess from a GitHub release.
#
#   curl -fsSL https://raw.githubusercontent.com/Tessaly-dev/tessaly/main/scripts/install.sh | sh
#
# It downloads the archive for this OS and CPU, checks its SHA-256 against
# checksums.txt, checks the cosign signature on checksums.txt when cosign is
# installed, and puts tess in ~/.local/bin. It never uses sudo.
#
# Settings, all optional:
#   TESS_CHANNEL      stable (default) or beta. beta is the newest minor
#                     line, stable the one before it.
#   TESS_VERSION      version to install, such as v0.1.0 (overrides TESS_CHANNEL)
#   TESS_INSTALL_DIR  folder for the binary (default: ~/.local/bin)
#   TESS_REQUIRE_SIGNATURE=1  stop if cosign is missing
#   TESS_DOWNLOAD_URL base URL of the release files, for mirrors and tests
#   TESS_RELEASES_FEED URL of the releases feed, for tests
set -eu

REPO="Tessaly-dev/tessaly"
IDENTITY="^https://github.com/${REPO}/\.github/workflows/release\.yml@refs/tags/v"
ISSUER="https://token.actions.githubusercontent.com"

say() { printf 'tess install: %s\n' "$*" >&2; }
fail() { say "$*"; exit 1; }

need() {
	command -v "$1" >/dev/null 2>&1 || fail "$1 is required"
}

detect_os() {
	case "$(uname -s)" in
	Linux) echo linux ;;
	Darwin) echo darwin ;;
	*) fail "$(uname -s) is not supported. On Windows, run this in WSL2." ;;
	esac
}

detect_arch() {
	case "$(uname -m)" in
	x86_64 | amd64) echo amd64 ;;
	arm64 | aarch64) echo arm64 ;;
	*) fail "CPU $(uname -m) is not supported. tess builds for amd64 and arm64." ;;
	esac
}

# channel_version picks the release for a channel from the public releases
# feed, so it needs no API token and no JSON parser. beta is the newest plain
# version. stable is the newest version of the minor line before it, or the
# newest version when there is only one line. Pre-releases are skipped.
channel_version() {
	feed=$(curl -fsSL --proto '=https,file' --proto-redir '=https' \
		"${TESS_RELEASES_FEED:-https://github.com/${REPO}/releases.atom}") ||
		fail "could not read the list of releases"
	versions=$(printf '%s\n' "$feed" |
		grep -oE 'releases/tag/v[0-9]+\.[0-9]+\.[0-9]+"' |
		sed -e 's|releases/tag/v||' -e 's|"||' |
		sort -u -t. -k1,1n -k2,2n -k3,3n)
	[ -n "$versions" ] || fail "no published release found"
	beta=$(printf '%s\n' "$versions" | tail -n 1)
	case "$1" in
	beta) echo "v$beta" ;;
	stable)
		stable=$(printf '%s\n' "$versions" | awk -F. -v line="${beta%.*}" '$1 "." $2 != line { s = $0 } END { print s }')
		echo "v${stable:-$beta}"
		;;
	*) fail "TESS_CHANNEL must be stable or beta, got '$1'" ;;
	esac
}

# valid_version accepts v1.2.3 and v1.2.3-rc.1, and nothing that could
# change a URL or a path.
valid_version() {
	printf '%s' "$1" | grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.]+)?$'
}

sha256() {
	if command -v sha256sum >/dev/null 2>&1; then
		sha256sum "$1" | cut -d ' ' -f 1
	elif command -v shasum >/dev/null 2>&1; then
		shasum -a 256 "$1" | cut -d ' ' -f 1
	else
		fail "sha256sum or shasum is required"
	fi
}

verify_signature() {
	if ! command -v cosign >/dev/null 2>&1; then
		[ "${TESS_REQUIRE_SIGNATURE:-0}" = 1 ] && fail "cosign is required to check the signature"
		say "cosign not found, so the signature was not checked. The SHA-256 was checked."
		return
	fi
	cosign verify-blob \
		--bundle "$1/checksums.txt.sigstore.json" \
		--certificate-identity-regexp "$IDENTITY" \
		--certificate-oidc-issuer "$ISSUER" \
		"$1/checksums.txt" >/dev/null 2>&1 || fail "the signature on checksums.txt is not valid"
	say "signature checked with cosign"
}

main() {
	need curl
	need tar
	need uname

	os=$(detect_os)
	arch=$(detect_arch)
	version=${TESS_VERSION:-}
	[ -n "$version" ] || version=$(channel_version "${TESS_CHANNEL:-stable}")
	valid_version "$version" || fail "TESS_VERSION must look like v0.1.0, got '$version'"
	base=${TESS_DOWNLOAD_URL:-https://github.com/${REPO}/releases/download/${version}}
	dir=${TESS_INSTALL_DIR:-$HOME/.local/bin}
	archive="tess_${version#v}_${os}_${arch}.tar.gz"

	tmp=$(mktemp -d)
	trap 'rm -rf "$tmp"' EXIT INT TERM

	say "downloading tess ${version} for ${os}/${arch}"
	for f in "$archive" checksums.txt checksums.txt.sigstore.json; do
		# Redirects stay on HTTPS, so nobody on the path can swap the files.
		curl -fsSL --proto '=https,file' --proto-redir '=https' -o "$tmp/$f" "$base/$f" ||
			fail "could not download $base/$f"
	done

	verify_signature "$tmp"

	want=$(awk -v f="$archive" '$2 == f { print $1 }' "$tmp/checksums.txt")
	[ -n "$want" ] || fail "$archive is not in checksums.txt"
	[ "$(sha256 "$tmp/$archive")" = "$want" ] || fail "SHA-256 of $archive does not match checksums.txt"

	tar -xzf "$tmp/$archive" -C "$tmp" tess
	mkdir -p "$dir"
	# Move into place in one step, so a running tess is never half written.
	cp "$tmp/tess" "$dir/.tess.new"
	chmod 0755 "$dir/.tess.new"
	mv -f "$dir/.tess.new" "$dir/tess"

	say "installed $("$dir/tess" version) to $dir/tess"
	case ":$PATH:" in
	*":$dir:"*) ;;
	*) say "add $dir to your PATH to run tess" ;;
	esac
}

main "$@"
