#!/bin/sh
# usage: curl -fsSL <server>/install.sh | sh -s [JOIN-CODE [YOUR NAME]]; AGENTMARK_BIN_DIR picks the install dir (default ~/.local/bin)
# AGENTMARK_PAIR=<pair code from the join page> before sh signs that browser in once the join succeeds (agentmark join reads it)
# test-only: AGENTMARK_DOWNLOAD_BASE replaces the GitHub release download URL, AGENTMARK_INSTALL_UNAME="<os> <arch>" replaces uname
set -eu

AGENTMARK_URL='__AGENTMARK_URL__'
AGENTMARK_RELEASE='__AGENTMARK_RELEASE__'
RELEASES_URL='https://github.com/Barney241/agentmark/releases'
LATEST_API_URL='https://api.github.com/repos/Barney241/agentmark/releases/latest'

fail() {
	printf 'agentmark install: %s\n' "$*" >&2
	exit 1
}

lowercase() {
	printf '%s' "$1" | tr '[:upper:]' '[:lower:]'
}

platform_os() {
	case "$(lowercase "$1")" in
	linux) echo linux ;;
	darwin) echo darwin ;;
	*) lowercase "$1" ;;
	esac
}

platform_arch() {
	case "$(lowercase "$1")" in
	x86_64 | amd64) echo amd64 ;;
	aarch64 | arm64) echo arm64 ;;
	*) lowercase "$1" ;;
	esac
}

detect_platform() {
	if [ -n "${AGENTMARK_INSTALL_UNAME:-}" ]; then
		raw_os=${AGENTMARK_INSTALL_UNAME%% *}
		raw_arch=${AGENTMARK_INSTALL_UNAME##* }
	else
		raw_os=$(uname -s)
		raw_arch=$(uname -m)
	fi
	os=$(platform_os "$raw_os")
	arch=$(platform_arch "$raw_arch")
	case "$os/$arch" in
	linux/amd64 | linux/arm64 | darwin/amd64 | darwin/arm64) ;;
	*) fail "unsupported platform $os/$arch; download agentmark for your platform from $RELEASES_URL" ;;
	esac
}

fetch() {
	if command -v curl >/dev/null 2>&1; then
		curl -fsSL -o "$2" "$1" || fail "download failed: $1"
	elif command -v wget >/dev/null 2>&1; then
		wget -q -O "$2" "$1" || fail "download failed: $1"
	else
		fail "curl or wget is required"
	fi
}

require_safe_tag() {
	case "$1" in
	'' | *[!A-Za-z0-9.-]*) fail "could not resolve the agentmark release; see $RELEASES_URL" ;;
	esac
}

resolve_release() {
	tag=$AGENTMARK_RELEASE
	if [ "$tag" = latest ]; then
		fetch "$LATEST_API_URL" "$workdir/latest.json"
		tag=$(sed -n 's/.*"tag_name": *"\([^"]*\)".*/\1/p' "$workdir/latest.json" | head -n 1)
	fi
	require_safe_tag "$tag"
	version=${tag#v}
}

sha256_of() {
	if command -v sha256sum >/dev/null 2>&1; then
		sha256sum "$1" | awk '{print $1}'
	elif command -v shasum >/dev/null 2>&1; then
		shasum -a 256 "$1" | awk '{print $1}'
	else
		fail "sha256sum or shasum is required to verify the download"
	fi
}

verify_checksum() {
	expected=$(awk -v name="$archive" '$2 == name || $2 == "*" name {print $1}' "$workdir/checksums.txt" | head -n 1)
	[ -n "$expected" ] || fail "$archive is not listed in checksums.txt"
	actual=$(sha256_of "$workdir/$archive")
	[ "$expected" = "$actual" ] || fail "checksum mismatch for $archive: expected $expected, got $actual"
}

download_and_verify() {
	archive="agentmark_${version}_${os}_${arch}.tar.gz"
	base=${AGENTMARK_DOWNLOAD_BASE:-$RELEASES_URL/download}
	printf 'Downloading %s (%s)\n' "$archive" "$tag"
	fetch "$base/$tag/$archive" "$workdir/$archive"
	fetch "$base/$tag/checksums.txt" "$workdir/checksums.txt"
	verify_checksum
	mkdir "$workdir/unpacked"
	tar -xzf "$workdir/$archive" -C "$workdir/unpacked"
	[ -f "$workdir/unpacked/agentmark" ] || fail "$archive does not contain agentmark"
}

install_binary() {
	bin_dir=${AGENTMARK_BIN_DIR:-${HOME:?set HOME or AGENTMARK_BIN_DIR}/.local/bin}
	mkdir -p "$bin_dir" || fail "cannot create $bin_dir; set AGENTMARK_BIN_DIR to a writable directory"
	staged="$bin_dir/.agentmark.$$"
	if ! { cp "$workdir/unpacked/agentmark" "$staged" && chmod 755 "$staged" && mv -f "$staged" "$bin_dir/agentmark"; }; then
		rm -f "$staged"
		fail "cannot write $bin_dir/agentmark; set AGENTMARK_BIN_DIR to a writable directory"
	fi
	binary="$bin_dir/agentmark"
	printf 'Installed agentmark %s to %s\n' "$tag" "$binary"
}

print_path_hint() {
	case ":${PATH:-}:" in
	*":$bin_dir:"*) ;;
	*)
		printf '%s is not on your PATH. Add it with:\n' "$bin_dir"
		printf '  export PATH="%s:%s"\n' "$bin_dir" "\$PATH"
		;;
	esac
}

pair_flag() {
	case "${AGENTMARK_PAIR:-}" in
	'' | *[!a-z0-9_]*) ;;
	*) printf ' --pair %s' "$AGENTMARK_PAIR" ;;
	esac
}

join_session() {
	if [ -z "$code" ]; then
		printf 'Run: agentmark join --server %s%s <CODE>\n' "$AGENTMARK_URL" "$(pair_flag)"
	elif [ -n "$name" ]; then
		join_with_name
	elif (: </dev/tty) 2>/dev/null; then
		"$binary" join --server "$AGENTMARK_URL" "$code" </dev/tty
	else
		printf 'Run: agentmark join --server %s%s %s\n' "$AGENTMARK_URL" "$(pair_flag)" "$code"
	fi
}

join_with_name() {
	if ! "$binary" join --server "$AGENTMARK_URL" --name "$name" "$code" </dev/null; then
		printf 'agentmark is installed. To try another name, run:\n' >&2
		printf "  agentmark join --server %s%s --name '<your name>' %s\n" "$AGENTMARK_URL" "$(pair_flag)" "$code" >&2
		exit 1
	fi
}

words_as_one_line() {
	IFS=' '
	printf '%s' "$*"
}

main() {
	code=${1:-}
	case "$code" in
	*[!A-Za-z0-9-]*) fail "join code may only contain letters, digits and dashes" ;;
	esac
	if [ $# -gt 0 ]; then
		shift
	fi
	name=$(words_as_one_line "$@")
	detect_platform
	workdir=$(mktemp -d)
	trap 'rm -rf "$workdir"' EXIT
	trap 'exit 1' INT TERM HUP
	resolve_release
	download_and_verify
	install_binary
	print_path_hint
	join_session
}

main "$@"
