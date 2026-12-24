import { connect } from "@arocomputer/ai"
import { script } from "@arocomputer/ai/test"

const ai = connect("openai/fixture", {
  key: "k",
  retries: 1,
  timeout: 5000,
  fetch: script({ status: 503 }, "Preview port 4173"),
})

const stream = ai.stream({
  messages: [{ role: "user", text: "Which port is my preview on?" }],
  onRetry: ({ status }) => console.log("Retrying after", status),
})
for await (const text of stream) process.stdout.write(text)
console.log()
if ((await stream.reply).outcome !== "text") throw new Error("Expected a complete reply")
