# Install Ai

Add Ai to a TypeScript, Go or Rust project. Use it where you can keep provider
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

## Rust

You need Rust 1.85 or newer. In an empty directory, run `cargo init` first.

```sh
cargo add aroai --features testing
cargo add tokio --features macros,rt-multi-thread,time
cargo add serde --features derive
cargo add serde_json schemars
```

The crate is `aroai` and the library in it is `ai`, so the guides write
`use ai::connect`. Ai runs on [Tokio](https://tokio.rs). The `testing` feature
adds the scripted model, and the guides use `serde`, `serde_json` and `schemars`
for typed answers and tools. Save each example as `src/main.rs`. Files without a
`main` function are functions to copy into your own crate.

If your project also uses the unrelated `ai` crate, rename this one in
`Cargo.toml` with `preview = { package = "aroai", version = "…" }` and write
`use preview::connect`.

## Check the import

Save this as `check.mts`, `main.go` or `src/main.rs`.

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

```rs
fn main() {
    println!("{:?}", ai::user("Ready"));
}
```

Run `bun check.mts`, `node check.mts`, `go run .` or `cargo run`. You should see `user`, or
`User { text: "Ready" }` in Rust. This sends no request and reads no key. Next, [get your first reply](first.md).

## Work from a checkout

Some guides link to scripts in the Ai repository. To run them, you need Git and
Bun.

```sh
git clone https://github.com/arocomputer/ai.git
cd ai
bun install --frozen-lockfile --ignore-scripts
bun run build
bun test/consumer/ts/tools.ts
```

The last command prints `Preview port 4173` without a key or a network request.

To try an unreleased change in your own TypeScript project, run `bun pm pack` in
the checkout, then `bun add /path/to/arocomputer-ai-VERSION.tgz` in the project.
In a Go project, run `go mod edit -replace aro.computer/ai=/path/to/ai/go`.
In a Rust project, run `cargo add aroai --path /path/to/ai/rust`.
