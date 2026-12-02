#!/bin/bash
# Drop embedded LLVM bitcode from go-libsql's prebuilt static archive.
#
# Go 1.26.11 and Go 1.27.4 reject an archive named by #cgo LDFLAGS when a
# member contains .llvmbc or .llvmcmd (https://go.dev/issue/83126). Rust
# leaves that bitcode next to the machine code the linker uses. GNU objcopy
# removes the bitcode and keeps the exported symbols and the archive index.
# The Go check still rejects real LTO sections such as .gnu.lto_*.
#
# Editing the extracted .go file has no effect: the go command reads module
# source from the verified zip. It does open the .a from disk, so stripping
# the archive in the module cache is what the link sees.
#
# Run once per machine after a clean module download. Docker runs it on every
# image build. Darwin archives are not rewritten: llvm-objcopy dropped their
# symbol index, and a broken Mach-O archive is worse than a clear link error.
set -euo pipefail

if ! command -v go >/dev/null 2>&1; then
	echo "strip_libsql_lto: go is not on PATH" >&2
	exit 1
fi

cd "$(dirname "$0")/.."

go mod download github.com/tursodatabase/go-libsql >/dev/null
moddir=$(go list -m -f '{{.Dir}}' github.com/tursodatabase/go-libsql)
goos=$(go env GOOS)
goarch=$(go env GOARCH)
host="$moddir/lib/${goos}_${goarch}/libsql_experimental.a"

if [[ ! -f "$host" ]]; then
	echo "strip_libsql_lto: missing $host" >&2
	exit 1
fi

if ! readelf -S -W "$host" >/dev/null 2>&1; then
	echo "strip_libsql_lto: $host is not an ELF archive." >&2
	echo "strip_libsql_lto: Go 1.26.11 and 1.27.4 reject its Mach-O bitcode, and this script does not rewrite Darwin archives." >&2
	echo "strip_libsql_lto: the server image is Linux. Build that with Docker, or wait for the Go fix (go.dev/issue/83126)." >&2
	exit 1
fi

if ! command -v objcopy >/dev/null 2>&1 || ! command -v readelf >/dev/null 2>&1; then
	echo "strip_libsql_lto: install binutils (objcopy and readelf)" >&2
	exit 1
fi

strip_elf() {
	local ar="$1"
	local dir tmp
	dir=$(dirname "$ar")
	chmod u+w "$dir" "$ar"
	tmp=$(mktemp)
	if ! objcopy --remove-section=.llvmbc --remove-section=.llvmcmd "$ar" "$tmp"; then
		rm -f "$tmp"
		return 1
	fi
	cp "$tmp" "$ar"
	rm -f "$tmp"
	chmod a-w "$ar" || true
}

# Do not use grep -q here. With pipefail, grep -q closes the pipe early,
# readelf dies with SIGPIPE, and the check reports a clean archive.
has_llvmbc() {
	readelf -S -W "$1" | grep -e '[.]llvmbc' -e '[.]llvmcmd' >/dev/null
}

# Only the archive for this GOOS/GOARCH is on the #cgo -L path. Sibling
# archives (other arches) are not scanned, and host objcopy cannot rewrite
# a foreign ELF machine anyway.
if has_llvmbc "$host"; then
	if ! strip_elf "$host"; then
		echo "strip_libsql_lto: objcopy failed for $host" >&2
		exit 1
	fi
fi

if has_llvmbc "$host"; then
	echo "strip_libsql_lto: .llvmbc or .llvmcmd still present in $host" >&2
	exit 1
fi

echo "strip_libsql_lto: $host has no .llvmbc or .llvmcmd section"
