# Install Ai

Use Bun or Node.js 24 or newer. Ai ships as an ES module with TypeScript
declarations. Use it where you can keep provider credentials private.

## Add the package

Run one of these commands in your project.

```sh
bun add @arocomputer/ai
```

```sh
npm install @arocomputer/ai
```

If you're starting in an empty directory, create a package with `npm init -y`
first. The examples use the `.mts` extension so Node treats them as TypeScript
modules even in a CommonJS project.

## Check the import

Save this as `check.mts`.

```ts
import { connect } from "@arocomputer/ai"

console.log(typeof connect)
```

Run `bun check.mts` or `node check.mts`. You should see `function`. This
checks the import without sending a request or reading a key.

## Choose how to try it

[Your first turn](first.md) includes an offline walkthrough and a hosted
request. For a server you already run, follow the
[local setup](providers.md#local-servers). If your project uses Go or Rust,
the [bridge examples](../examples/README.md#rust-and-go) run the TypeScript
client in a Node process.
