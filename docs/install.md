# Install Ai

Use Bun or Node.js 24 or newer. Ai ships as an ES module with TypeScript
declarations. Use it where you can keep provider credentials private.

## Add the package

Run one of these commands in your project. If you're starting in an empty
directory, run `bun init -y` or `npm init -y` first to create a
`package.json`.

```sh
bun add @arocomputer/ai
```

```sh
npm install @arocomputer/ai
```

The examples use `.mts` so Node treats each file as a TypeScript ES module,
even in a CommonJS project.

## Try the source build

Streaming iterators, the additional provider presets, typed tools and
catalog discovery are unreleased. To try them in a separate project,
run `bun pm pack` in the [example checkout](first.md#run-the-example).
Install the resulting archive in your project with
`bun add /path/to/arocomputer-ai-0.1.0.tgz`, using its actual path.
`npm install` takes the same file.
The workspace still uses the last published version number.

## Check the import

Save this as `check.mts`.

```ts
import { connect } from "@arocomputer/ai"

console.log(typeof connect)
```

Run `bun check.mts` or `node check.mts`. You should see `function`. This
checks the import without sending a request or reading a key.

## Choose how to try it

- **With an OpenAI key**, [stream a reply](first.md#stream-a-live-reply) in this project.
- **With an Anthropic key**, [switch the example to Claude](providers.md#openai-and-anthropic).
- **With a local server**, [connect to its API](providers.md#local-servers).
- **Without a provider**, [run the offline example](first.md#run-the-example) in a separate checkout.

For Go, use the [native client](../go/README.md). For Rust, the
[bridge example](../examples/README.md#go-and-rust) runs the TypeScript client
in a Node process.
