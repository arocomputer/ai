#!/bin/sh
# Compile both callers and exercise the same offline turn through each.
set -eu
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
go build -o "$work/go-client" test/consumer/bridge/main.go
rustc --edition=2021 -o "$work/rust-client" test/consumer/bridge/main.rs
for client in "$work/go-client" "$work/rust-client"; do
  answer=$("$client")
  test "$answer" = 'Offline echo What is a merge base?'
  echo "Verified ${client##*/}"
done
