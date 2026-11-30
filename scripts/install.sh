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
#   TESS_CHANNEL      stable (default), beta or nightly. beta is the newest
#                     minor line, stable the one before it. nightly is last
#                     night's build of main, which may be broken.
#   TESS_VERSION      version to install, such as v0.1.0 or a nightly tag such
#                     as nightly-20261130-abc1234 (overrides TESS_CHANNEL)
#   TESS_INSTALL_DIR  folder for the binary (default: ~/.local/bin)
#   TESS_REQUIRE_SIGNATURE=1  stop if cosign is missing
#   TESS_DOWNLOAD_URL base URL of the release files, for mirrors and tests
#   TESS_RELEASES_FEED URL of the releases feed, for tests
set -eu

REPO="Tessaly-dev/tessaly"
IDENTITY="^https://github.com/${REPO}/\.github/workflows/release\.yml@refs/tags/v"
# Nightly builds are signed by the nightly workflow on main, and only a
# nightly install accepts that signature.
NIGHTLY_IDENTITY="^https://github.com/${REPO}/\.github/workflows/nightly\.yml@refs/heads/main\$"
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
# nightly is the newest nightly-DATE-COMMIT release, which comes first in the
# feed.
channel_version() {
	feed=$(curl -fsSL --proto '=https,file' --proto-redir '=https' \
		"${TESS_RELEASES_FEED:-https://github.com/${REPO}/releases.atom}") ||
		fail "could not read the list of releases"
	if [ "$1" = nightly ]; then
		tag=$(printf '%s\n' "$feed" |
			grep -oE 'releases/tag/nightly-[0-9]{8}-[0-9a-f]{7,40}"' |
			head -n 1 | sed -e 's|releases/tag/||' -e 's|"||')
		[ -n "$tag" ] || fail "no nightly release found"
		echo "$tag"
		return
	fi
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
	*) fail "TESS_CHANNEL must be stable, beta or nightly, got '$1'" ;;
	esac
}

# valid_version accepts v1.2.3 and v1.2.3-rc.1, and nothing that could
# change a URL or a path.
valid_version() {
	printf '%s' "$1" | grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.]+)?$'
}

# is_nightly accepts a nightly tag such as nightly-20261130-abc1234.
is_nightly() {
	printf '%s' "$1" | grep -Eq '^nightly-[0-9]{8}-[0-9a-f]{7,40}$'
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
		--certificate-identity-regexp "$2" \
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
	identity=$IDENTITY
	nightly=false
	if is_nightly "$version"; then
		nightly=true
		identity=$NIGHTLY_IDENTITY
		say "nightly builds are not reviewed as releases and may be broken"
	else
		valid_version "$version" || fail "TESS_VERSION must look like v0.1.0, got '$version'"
	fi
	base=${TESS_DOWNLOAD_URL:-https://github.com/${REPO}/releases/download/${version}}
	dir=${TESS_INSTALL_DIR:-$HOME/.local/bin}

	tmp=$(mktemp -d)
	trap 'rm -rf "$tmp"' EXIT INT TERM

	get() {
		# Redirects stay on HTTPS, so nobody on the path can swap the files.
		curl -fsSL --proto '=https,file' --proto-redir '=https' -o "$tmp/$1" "$base/$1" ||
			fail "could not download $base/$1"
	}
	get checksums.txt
	get checksums.txt.sigstore.json
	verify_signature "$tmp" "$identity"

	if [ "$nightly" = true ]; then
		# The nightly's version is in its file names, so read it from the
		# signed checksums.
		archive=$(awk -v s="_${os}_${arch}.tar.gz" 'substr($2, length($2) - length(s) + 1) == s && $2 ~ /^tess_0\.0\.0-nightly\.[0-9a-z.]+_/ { print $2 }' "$tmp/checksums.txt")
		[ -n "$archive" ] || fail "no nightly archive for ${os}/${arch}"
	else
		archive="tess_${version#v}_${os}_${arch}.tar.gz"
	fi
	say "downloading tess ${version} for ${os}/${arch}"
	get "$archive"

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
