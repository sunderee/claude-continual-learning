#!/bin/sh
# Prepares a release: sets VERSION and the version in plugin.json, builds the
# four release binaries and writes checksums.txt beside go.mod. Run it through
# make, from solution/:
#
#	make release-prep VERSION=x.y.z
#
# VERSION comes from the environment and is checked before anything is
# changed. If a later step fails, VERSION, plugin.json and checksums.txt are
# put back as they were.
set -eu

fail() {
	printf 'release-prep: %s\n' "$1" >&2
	exit 1
}

# Only digits and dots get past the first check, so the value is one line
# when grep sees it.
version=${VERSION-}
case $version in
'' | *[!0-9.]*) fail 'VERSION must be MAJOR.MINOR.PATCH, such as 1.2.3, with no "v" and nothing else' ;;
esac
printf '%s\n' "$version" | grep -Eqx '(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)' ||
	fail 'VERSION must be MAJOR.MINOR.PATCH, such as 1.2.3, with no "v" and nothing else'

manifest=.claude-plugin/plugin.json
dist=${DIST:-dist}
make=${MAKE:-make}

version_backup=$(mktemp)
manifest_backup=$(mktemp)
checksums_backup=$(mktemp)
cp VERSION "$version_backup"
cp "$manifest" "$manifest_backup"
had_checksums=no
if [ -e checksums.txt ]; then
	cp checksums.txt "$checksums_backup"
	had_checksums=yes
fi

finish() {
	status=$?
	if [ "$status" -ne 0 ]; then
		cp "$version_backup" VERSION
		cp "$manifest_backup" "$manifest"
		if [ "$had_checksums" = yes ]; then
			cp "$checksums_backup" checksums.txt
		else
			rm -f checksums.txt
		fi
		printf 'release-prep: failed; VERSION, plugin.json and checksums.txt are as they were\n' >&2
	fi
	rm -f "$version_backup" "$manifest_backup" "$checksums_backup" "$manifest.tmp"
	exit "$status"
}
trap finish EXIT
trap 'exit 1' HUP INT TERM

printf '%s\n' "$version" >VERSION

# plugin.json keeps its layout: only the value on its one top-level
# "version" line changes.
sed -E 's/^(  "version": )"[^"]*",$/\1"'"$version"'",/' "$manifest" >"$manifest.tmp"
[ "$(grep -cxF "  \"version\": \"$version\"," "$manifest.tmp")" = 1 ] ||
	fail "$manifest has no single top-level line '  \"version\": \"...\",' to update"
mv "$manifest.tmp" "$manifest"

"$make" cross checksums DIST="$dist"
cp "$dist/checksums.txt" checksums.txt

# The binary for this machine, if there is one, must report the new version.
host=$dist/continual-learning_$(go env GOOS)_$(go env GOARCH)
if [ -x "$host" ]; then
	reported=$("$host" version)
	[ "$reported" = "$version" ] || fail "$host reports version $reported, not $version"
fi

printf 'release-prep: %s is ready. Commit VERSION, %s and checksums.txt, then tag v%s.\n' \
	"$version" "$manifest" "$version"
