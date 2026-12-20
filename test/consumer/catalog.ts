// Resolve a reviewed models.dev snapshot offline, including a nested model ID.
import { list, parse } from "@arocomputer/ai/models"

const catalog = parse({
  gateway: {
    id: "gateway",
    name: "Example",
    api: "https://example.invalid/v1",
    models: {
      "org/small": {
        id: "org/small",
        name: "Small",
        tool_call: true,
        limit: { context: 8192, output: 1024 },
        provider: { npm: "@ai-sdk/openai" },
      },
    },
  },
})
const [model] = list(catalog, { provider: "gateway", tools: true, input: 4096, output: 1024 })
if (!model) throw new Error("No compatible model")
console.log(model.id, model.protocol, model.context)
