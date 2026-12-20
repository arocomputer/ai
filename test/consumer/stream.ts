import { connect } from "@arocomputer/ai"
import { events } from "./fixture.ts"

let attempts = 0
const ai = connect("openai/fixture", {
  key: "k",
  retries: 1,
  timeout: 5000,
  fetch: async () => {
    if (++attempts === 1) return new Response("", { status: 503, headers: { "retry-after": "0" } })
    return events(
      { type: "response.output_text.delta", delta: "Preview port " },
      { type: "response.output_text.delta", delta: "4173" },
      {
        type: "response.completed",
        response: {
          status: "completed",
          output: [{ type: "message", content: [{ type: "output_text", text: "Preview port 4173" }] }],
          usage: { input_tokens: 8, output_tokens: 4 },
        },
      },
    )
  },
})

const stream = ai.stream({
  messages: [{ role: "user", text: "Which port is my preview on?" }],
  onRetry: ({ status }) => console.log("Retrying after", status),
})
for await (const text of stream) process.stdout.write(text)
console.log()
if ((await stream.reply).outcome !== "text") throw new Error("Expected a complete reply")
