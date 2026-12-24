// Compare text-token estimates for 1,000 tool-enabled turns before choosing a model.
import * as models from "@arocomputer/ai/models"
import { readFileSync } from "node:fs"

const [provider = "openai", path] = process.argv.slice(2)
const catalog = path ? models.parse(JSON.parse(readFileSync(path, "utf8"))) : await models.load()
const usage = { input: 16000, output: 1000, cached: 0 }
const matches = models.list(catalog, { provider, tools: true, input: usage.input, output: usage.output })
if (!matches.length) throw new Error("No matching models for " + provider)
const priced = []
for (const model of matches) {
  const usd = models.cost(model, { usage })?.total
  if (usd !== undefined) priced.push({ id: model.id, usd })
}
console.log(provider, "· 1,000 turns · 16k input + 1k output per turn")
for (const { id, usd } of priced.sort((a, b) => a.usd - b.usd || a.id.localeCompare(b.id)).slice(0, 5))
  console.log("$" + (usd * 1000).toFixed(2), id)
console.log(matches.length - priced.length, "models omitted with unknown pricing")
