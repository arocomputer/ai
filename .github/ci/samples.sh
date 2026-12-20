#!/bin/sh
# Write every sample in the guides to a file under OUT, so CI compiles what
# readers copy. Each ```ts or ```go block must be a whole file. A Go sample gets
# a folder of its own, as main.go or, when it holds a test, main_test.go.
# usage: samples.sh ts|go OUT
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
    printf "%s", text > file
    close(file)
    next
  }
  inside { text = text $0 "\n" }
' README.md go/README.md docs/*.md
