#!/bin/sh
# Check the native Go client offline: formatting, a tidy module, vet, race
# tests over the portable fixtures and fuzz seeds, then an application and every
# Go sample in the guides, built from a separate module the way a consumer
# imports it.
set -eu

cd "$(dirname "$0")/../../go"
unformatted=$(gofmt -l .)
if [ -n "$unformatted" ]; then
  printf 'Run gofmt on:\n%s\n' "$unformatted" >&2
  exit 1
fi
go mod tidy -diff
go vet ./...
# The fixtures live outside the module, where the test cache can't see edits.
go test -count=1 -race ./...

module=$(go list -m -f '{{.Dir}}')
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
cp ../consumers/go/main.go "$work/"
cd "$work"
export GOFLAGS=-mod=mod GOPROXY=off
go mod init example.invalid/consumer 2> /dev/null
go mod edit -replace "aro.computer/ai=$module" -require aro.computer/ai@v0.0.0
answer=$(go run .)
test "$answer" = 'tools port preview 12'
echo "Verified a Go consumer"

mkdir guides
sh "$module/../.github/ci/samples.sh" go "$work/guides"
unformatted=$(gofmt -l guides)
if [ -n "$unformatted" ]; then
  printf 'Run gofmt on these samples, numbered by guide:\n%s\n' "$unformatted" >&2
  exit 1
fi
go build ./guides/...
go test ./guides/...
echo "Verified the Go samples"

# The benchmark is a module of its own. Run each case once, so it keeps working.
cd "$module/../bench/go"
go vet ./...
go test -run '^$' -bench Decode -benchtime 1x > /dev/null
echo "Verified the Go benchmark"
