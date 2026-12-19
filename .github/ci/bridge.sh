#!/bin/sh
# Compile the Rust caller and exercise an offline turn through the Node bridge.
set -eu
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
rustc --edition=2021 -o "$work/rust-client" test/consumer/bridge/main.rs
answer=$("$work/rust-client")
test "$answer" = 'Offline echo What is a merge base?'
echo "Verified rust-client"
