#!/bin/sh
# Check the native Rust client offline: formatting, lints, tests over the
# portable fixtures with every feature and with none, and the API docs. Then
# package the crate as crates.io would get it, and build an application and
# every Rust sample in the guides against that package from a separate crate.
#
# With --tests, run only what can differ between platforms: the tests, the
# packaged crate's consumer and the samples' tests. Formatting, lints, docs and
# the benchmark come out the same everywhere, so CI checks them on Linux alone.
# usage: rust.sh [--tests]
set -eu

case "${1-}" in
  "") full=true ;;
  --tests) full=false ;;
  *) echo "usage: rust.sh [--tests]" >&2; exit 2 ;;
esac

cd "$(dirname "$0")/../../rust"
if $full; then
  cargo fmt --check
  cargo clippy --locked --all-targets --all-features -- -D warnings
  cargo clippy --locked --all-targets --no-default-features -- -D warnings
fi
cargo test --locked --all-features
cargo test --locked --no-default-features
if $full; then
  RUSTDOCFLAGS='-D warnings' cargo doc --locked --no-deps --all-features
fi
echo "Verified the Rust client"
# Cargo names its own paths the way the platform does, which a path from the
# shell isn't on Windows. The consumer shares this build directory, which
# already holds every dependency.
manifest=$(cargo locate-project --message-format plain)
export CARGO_TARGET_DIR="${manifest%Cargo.toml}target"
rm -rf target/package
cargo package --locked --offline --allow-dirty --no-verify
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
tar -xzf target/package/aroai-*.crate -C "$work"
mv "$work"/aroai-* "$work/aroai"
mkdir -p "$work/consumer/src" "$work/consumer/examples" "$work/consumer/tests"
cp ../consumers/rust/main.rs "$work/consumer/src/"
# The client's lock file pins what the consumer resolves.
cp Cargo.lock "$work/consumer/"
samples=$(pwd)/../.github/ci/samples.sh
bench=$(pwd)/../bench/rust
cd "$work/consumer"
cat > Cargo.toml <<'TOML'
[package]
name = "consumer"
version = "0.0.0"
edition = "2024"
publish = false

[dependencies]
aroai = { path = "../aroai", features = ["chatgpt", "openrouter", "test"] }
schemars = "1"
serde = { version = "1", features = ["derive"] }
serde_json = "1"
tokio = { version = "1", features = ["macros", "rt-multi-thread", "time"] }
TOML
answer=$(cargo run --offline --quiet)
test "$answer" = 'tools port preview 12'
echo "Verified a Rust consumer"

sh "$samples" rs "$work/consumer"
# A sample without a main function is code to copy, so it builds as a module.
for sample in src/*_md*.rs; do
  echo "pub mod $(basename "$sample" .rs);" >> src/lib.rs
done
if $full; then
  cargo fmt --check
  cargo clippy --offline --quiet --all-targets -- -D warnings
else
  # Clippy isn't there to build the samples that have a main function.
  cargo check --offline --quiet --examples
fi
cargo test --offline --quiet --tests
echo "Verified the Rust samples"

# The benchmark is a crate of its own. Lint it, so it keeps building.
if $full; then
  cargo fmt --check --manifest-path "$bench/Cargo.toml"
  cargo clippy --locked --quiet --manifest-path "$bench/Cargo.toml" -- -D warnings
  echo "Verified the Rust benchmark"
fi
