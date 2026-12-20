# Install Ai

Add Ai to a TypeScript or Go project. Use it where you can keep provider
credentials private, such as a server or a local app.

## TypeScript

You need Bun, or Node.js 24 or newer. In an empty directory, run `bun init -y`
or `npm init -y` first.

```sh
bun add --exact @arocomputer/ai
```

```sh
npm install --save-exact @arocomputer/ai
```

Both pin the exact version, because any release before 1.0 can change the API.
The guides save files as `.mts` so Node treats each one as a TypeScript ES
module, even in a CommonJS project.

## Go

You need Go 1.27 or newer. In an empty directory, run
`go mod init example.org/demo` first.

```sh
go get aro.computer/ai
```

Go records the exact version in `go.mod`, and it changes only when you ask. Save
each example as `main.go` in a directory of its own. Files that start with
`package preview` are functions to copy into your own package.

## Check the import

Save this as `check.mts` or `main.go`.

```ts
import { user } from "@arocomputer/ai"

console.log(user("Ready").role)
```

```go
package main

import (
	"fmt"

	"aro.computer/ai"
)

func main() {
	fmt.Println(ai.User("Ready").Role)
}
```

Run `bun check.mts`, `node check.mts` or `go run .`. You should see `user`. This
sends no request and reads no key. Next, [get your first reply](first.md).

## Work from a checkout

Some guides link to scripts in the Ai repository. To run them, you need Git and
Bun.

```sh
git clone https://github.com/arocomputer/ai.git
cd ai
bun install --frozen-lockfile --ignore-scripts
bun run build
bun test/consumer/tools.ts
```

The last command prints `Preview port 4173` without a key or a network request.

To try an unreleased change in your own TypeScript project, run `bun pm pack` in
the checkout, then `bun add /path/to/arocomputer-ai-VERSION.tgz` in the project.
In a Go project, run `go mod edit -replace aro.computer/ai=/path/to/ai/go`.

For Rust, the [bridge example](../test/consumer/README.md#rust) runs the
TypeScript client in a Node process.
