// Typed parsing is opt-in. Plain tool callers retain the original argument string.
import type { Call, ToolSpec } from "../turn.ts"

export type Tool<Name extends string = string, T = unknown> = ToolSpec & {
  name: Name
  parse: (value: unknown) => T
}

/** Pair a wire schema with a local validator that throws on invalid arguments. */
export function tool<const Name extends string, T>(definition: Tool<Name, T>): Tool<Name, T> {
  return definition
}

type Parsed<T> = T extends Tool<infer Name, infer Args> ? { id: string; name: Name; args: Args } : never

/** Parse a whole batch before the caller acts. Parsers should have no side effects. */
export function parseCalls<T extends Tool>(calls: readonly Call[], tools: readonly T[]): Parsed<T>[] {
  const byName = new Map(tools.map((t) => [t.name, t]))
  if (byName.size !== tools.length) throw new Error("Duplicate tool name")
  const ids = new Set<string>()
  return calls.map((call) => {
    const spec = byName.get(call.name)
    if (!spec || !call.id.trim() || ids.has(call.id)) throw new Error("Unknown tool or invalid call ID")
    ids.add(call.id)
    const value: unknown = JSON.parse(call.arguments)
    if (!value || typeof value !== "object" || Array.isArray(value))
      throw new Error("Expected object arguments")
    checkKeys(call.arguments)
    const args = spec.parse(value)
    if (args && typeof args === "object" && "then" in args && typeof args.then === "function") {
      void Promise.resolve(args).catch(() => {})
      throw new TypeError("Tool parsers must be synchronous")
    }
    return { id: call.id, name: call.name, args } as Parsed<T>
  })
}

// JSON.parse accepts duplicate names, including equivalent Unicode escapes.
function checkKeys(json: string) {
  const objects: Set<string>[] = []
  for (const [token] of json.matchAll(/[{}]|"(?:[^"\\]|\\.)*"(?:\s*:)?/g)) {
    if (token === "{") objects.push(new Set())
    else if (token === "}") objects.pop()
    else if (token.endsWith(":")) {
      const name = JSON.parse(token.slice(0, -1))
      const keys = objects.at(-1)!
      if (keys.has(name)) throw new Error("Duplicate tool argument")
      keys.add(name)
    }
  }
}
