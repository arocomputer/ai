// Compare text-token estimates for 1,000 tool-enabled turns before choosing a model.
import { estimateCost, listModels, loadCatalog, parseCatalog } from "@arocomputer/ai"
import { readFileSync } from "node:fs"

const [provider = "openai", path] = process.argv.slice(2)
const catalog = path ? parseCatalog(JSON.parse(readFileSync(path, "utf8"))) : await loadCatalog()
const usage = { input: 16000, output: 1000, cached: 0 }
const matches = listModels(catalog, { provider, tools: true, input: usage.input, output: usage.output })
if (!matches.length) throw new Error("No matching models for " + provider)
const priced = []
for (const model of matches) {
  const cost = estimateCost(model, { usage, usageKnown: true })
  if (cost !== undefined) priced.push({ id: model.id, cost })
}
console.log(provider, "· 1,000 turns · 16k input + 1k output per turn")
for (const { id, cost } of priced.sort((a, b) => a.cost - b.cost || a.id.localeCompare(b.id)).slice(0, 5))
  console.log("$" + (cost * 1000).toFixed(2), id)
console.log(matches.length - priced.length, "models omitted with unknown pricing")
