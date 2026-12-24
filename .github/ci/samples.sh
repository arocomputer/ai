#!/bin/sh
# Write every sample in the guides to a file under OUT, so CI compiles what
# readers copy. Each ```ts, ```go or ```rs block must be a whole file. A Go
# sample gets a folder of its own, as main.go or, when it holds a test,
# main_test.go. A Rust sample goes to OUT/examples when it has a main function,
# OUT/tests when it holds a test and OUT/src when it is code to copy.
# usage: samples.sh ts|go|rs OUT
set -eu
language=$1 out=$2
cd "$(dirname "$0")/../.."
awk -v language="$language" -v out="$out" '
  FNR == 1 { name = FILENAME; gsub(/[\/.]/, "_", name); n = 0; inside = 0 }
  !inside && $0 == "```" language { inside = 1; n++; text = ""; next }
  inside && $0 == "```" {
    inside = 0
    file = out "/" name n "." language
    if (language == "go") {
      system("mkdir \"" out "/" name n "\"")
      file = out "/" name n "/main" (text ~ /\nfunc Test/ ? "_test" : "") ".go"
    }
    if (language == "rs") {
      kind = text ~ /\n#\[(tokio::)?test\]/ ? "tests" : text ~ /(^|\n)(async )?fn main/ ? "examples" : "src"
      file = out "/" kind "/" tolower(name) n ".rs"
    }
    printf "%s", text > file
    close(file)
    next
  }
  inside { text = text $0 "\n" }
' README.md ts/README.md go/README.md rust/README.md docs/*.md