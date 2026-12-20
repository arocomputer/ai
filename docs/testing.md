# Test without a model

Check how your app handles a reply, a tool call or a failure without a key, a
network connection or a bill. Write the replies you need, and `script` plays them
back in order.

## Script a tool call

This test runs a whole tool exchange. Save it as `port.test.mts` in
[your project](install.md) and run `node --test port.test.mts`.

```ts
import assert from "node:assert/strict"
import { test } from "node:test"
import { answer, connect, user, type Client, type Message } from "@arocomputer/ai"
import { script } from "@arocomputer/ai/test"

// Your app's code takes the client, so a test can pass one with a script.
async function ask(ai: Client, question: string) {
  const tools = [{ name: "preview_port", description: "Read the preview port.", schema: { type: "object" } }]
  const messages: Message[] = [user(question)]
  const first = await ai.generate({ messages, tools })
  if (first.calls.some((call) => call.name !== "preview_port")) throw new Error("Unexpected tool")
  messages.push(first.message, ...first.calls.map((call) => answer(call, "4173")))
  return (await ai.generate({ messages, tools })).text
}

test("the app answers the port lookup", async () => {
  const model = script({ calls: [{ name: "preview_port" }] }, "It's on port 4173.")
  const ai = connect("openai/test", { key: "test", fetch: model })

  assert.equal(await ask(ai, "Which port?"), "It's on port 4173.")
  assert.equal(model.requests.length, 2)
  assert.match(JSON.stringify(model.requests[1]!.body), /4173/)
})
```

`script` replaces only the network. Ai still builds the real request and checks
the reply, for any provider you connect to. A script shows that your app handles
a reply. To find out how a real model behaves, [probe it](evaluate.md).

## Choose the replies

A string is a complete text reply. Use an object for anything else.

| Field | What the model does |
| --- | --- |
| `text` | Writes this text |
| `calls` | Calls these tools. `arguments` is an object or JSON text, `{}` by default. |
| `usage` | Reports `input`, `output` and optional `cached` tokens. Without it, the reply has no usage. |
| `outcome` | Stops early as `"refused"` or `"truncated"` |
| `status` | Fails with this HTTP status. With `retries`, Ai tries a temporary failure such as 503 again at once. |

Your code gets an error with the code `script_ended` if it sends more requests
than you scripted.

## Check what was sent

`model.requests` lists each request's `url` and `body`, in the provider's own
format. It never holds the key.

In Go, use [`aitest.Script`](../go/README.md#test-without-a-model).