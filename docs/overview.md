# What is Ai?

Ai is a TypeScript toolkit for building AI-powered software. Use it to stream
text, let a model request a tool or get a structured answer you can validate.
It runs on Bun and Node.js 24+ with no runtime dependencies.

## Choose a starting point

| What you have | What to try |
| --- | --- |
| No API key | [Run the offline example](first.md#run-the-example) with Bun. |
| An existing project | [Install Ai](install.md) and [stream a reply](first.md#stream-a-live-reply). |
| A model running locally | [Chat with memory](../examples/README.md#chat-with-memory) or [look up an order](../examples/README.md#look-up-an-order). |
| A subscription | [Check which accounts your app can use](accounts.md). |
| A working client | [Ask a follow-up](usage.md), [call a tool](tools.md) or [validate JSON](structured.md). |
| A failed request | [Find the cause](errors.md) using the outcome or error code. |

Follow [the source build instructions](install.md#try-the-source-build) for
unreleased features, including [streaming iterators](stream.md).

## Where is my preview?

A developer asks your app, “Which port is my preview running on?”

If the question includes the server’s startup log, the model can read the
port from it. Without the log, the model needs a way to look up the port.
In the [offline example](../test/consumer/tools.ts), your app provides a tool
called `preview_port`.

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

One call to `ai.complete()` asks the model for one response. That’s a turn.
The tool example takes two turns. In the first, the model asks for the port.
Your app looks it up and sends the result with the conversation in the
second call. The model can now answer the user.

Ai translates messages for the provider, reads the stream and checks the
response. Your application stores the conversation, approves actions and
decides when to stop. The same client can serve independent conversations.
