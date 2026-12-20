import { connect } from "@arocomputer/ai"
import { events } from "./fixture.ts"

let attempts = 0
const ai = connect({
  provider: "openai",
  model: "fixture",
  apiKey: "k",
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

for await (const event of ai.stream({
  messages: [{ role: "user", text: "Which port is my preview on?" }],
  onRetry: ({ status }) => console.log("Retrying after", status),
})) {
  if (event.type === "text") process.stdout.write(event.text)
  else if (event.response.outcome !== "text") throw new Error("Expected a complete reply")
}
console.log()
