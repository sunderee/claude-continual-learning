#!/bin/sh
# Checks a release before it is published: the tag must name VERSION, and
# the four binaries built from this source must have exactly the checksums
# in checksums.txt. The release workflow runs it through make, from solution/:
#
#	TAG=vx.y.z make release-verify
#
# TAG comes from the environment, never from a command line, and reaches no
# shell but this one, quoted.
set -eu

fail() {
	printf 'release-verify: %s\n' "$1" >&2
	exit 1
}

tag=${TAG-}
[ -n "$tag" ] || fail 'TAG must name the tag being released, such as v1.2.3'
version=$(cat VERSION)
[ "$tag" = "v$version" ] || fail "the tag does not name the version in VERSION, $version: it should be v$version"
[ -f checksums.txt ] || fail 'there is no checksums.txt: make release-prep writes it, and it is committed before tagging'

dist=${DIST:-dist}
"${MAKE:-make}" cross checksums DIST="$dist"
if ! cmp -s checksums.txt "$dist/checksums.txt"; then
	printf 'release-verify: the binaries built from this source do not have the checksums in checksums.txt:\n' >&2
	diff checksums.txt "$dist/checksums.txt" >&2 || true
	exit 1
fi
printf 'release-verify: the four binaries built for %s have the checksums in checksums.txt\n' "$version"
