# What is Ai?

Ai is a TypeScript toolkit for building AI-powered software. Use it to stream
text, let a model request a tool or get a structured answer you can validate.
It runs on Bun and Node.js 24+ with no runtime dependencies.

## Where is my preview?

Imagine you're building a developer tool. Someone starts a preview server,
closes the terminal and asks your app, “Which port is the preview on?”

If you have the startup log, you can send it with the question. The model
can read the log and explain why the port changed. Without the log, a model
might guess the default port. Your app already knows the real one.

Give the model a tool named `preview_port`. Here's the exchange in the
[offline example](../examples/tools.ts).

| Who | What happens |
| --- | --- |
| User | Asks which port the preview is on. |
| Model | Requests `preview_port` with an empty argument object. |
| App | Checks the call and returns `4173` with the matching call ID. |
| Model | Answers “Preview port 4173”. |

The model never needs shell access. Your app decides exactly what information
to share. If all you need is a button that opens the preview, you can use the
port your app already knows and skip the model entirely.

## What is a turn?

A turn starts when you pass messages to `ai.complete()` and ends when the
model finishes responding. The example above takes two turns. The first
returns a proposed call. The second uses its result to answer the user.

Ai translates messages for the provider, reads the stream and checks the
response. Your application stores the conversation, approves actions and
decides when to stop. The same client can serve independent conversations.

## Choose a starting point

[Install Ai](install.md) to work in your own project, or go straight to
[your first turn](first.md) to see the exchange without an account. If you
already have a model connection, try [structured answers](structured.md)
to extract a port from a log.
