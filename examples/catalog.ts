// Resolve a reviewed models.dev snapshot offline, including a nested model ID.
import { find, parseCatalog } from "@arocomputer/ai"

const catalog = parseCatalog({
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
const model = find(catalog, "gateway/org/small")
if (!model.tools || !model.context || model.context < 4096) throw new Error("Model cannot handle this task")
console.log(model.id, model.protocol, model.context)
