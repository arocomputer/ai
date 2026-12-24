#!/bin/sh
# Make the crate ready to package at a version. The repository keeps the crate
# at 0.0.0, because a Rust release is its tag: the release workflow sets the
# tag's version here and adds the license files that live at the root.
# usage: crate.sh VERSION
set -eu
version=$1
cd "$(dirname "$0")/../../rust"
case "$version" in
  [0-9]*.[0-9]*.[0-9]*) ;;
  *) echo "Expected a version such as 0.2.0, not $version." >&2; exit 1 ;;
esac
sed "s/^version = \"0\\.0\\.0\"\$/version = \"$version\"/" Cargo.toml > Cargo.toml.new
mv Cargo.toml.new Cargo.toml
grep -q "^version = \"$version\"\$" Cargo.toml || { echo "Cargo.toml isn't at 0.0.0." >&2; exit 1; }
# The lock file names the crate's own version too.
cargo update --workspace --quiet
cp ../LICENSE ../NOTICE .