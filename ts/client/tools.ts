// Typed parsing is opt-in. Plain tool callers retain the original argument string.
import { check, describe, standard, type JSONSchema, type Schema } from "../schema.ts"
import type { Call, Tool } from "../turn.ts"
import { parseUnique } from "../transport/json.ts"

/**
 * Define a tool whose arguments `decode` checks and types. Pass a Standard Schema, or a JSON
 * Schema with a `parse` that throws on invalid arguments.
 */
export function tool<const Name extends string, T>(definition: {
  name: Name
  description: string
  schema: Schema<T>
}): Tool<Name, T>
export function tool<const Name extends string, T>(definition: {
  name: Name
  description: string
  schema: JSONSchema
  parse: (value: unknown) => T
}): Tool<Name, T>
export function tool(definition: Tool): Tool {
  const { schema } = definition
  if (!standard(schema)) return definition
  return { ...definition, schema: describe(schema), parse: (value) => check(schema, value) }
}

type Parsed<T> = T extends Tool<infer Name, infer Args> ? { id: string; name: Name; args: Args } : never

/** Parse a whole batch before the caller acts. Parsers should have no side effects. */
export function decode<T extends Tool>(calls: readonly Call[], tools: readonly T[]): Parsed<T>[] {
  const parsers = new Map(
    tools.map(({ name, parse }) => {
      if (!parse) throw new Error(`Tool ${name} has no parser. Define it with tool()`)
      return [name, parse]
    }),
  )
  if (parsers.size !== tools.length) throw new Error("Duplicate tool name")
  const ids = new Set<string>()
  return calls.map((call) => {
    const parse = parsers.get(call.name)
    if (!parse || !call.id.trim() || ids.has(call.id)) throw new Error("Unknown tool or invalid call ID")
    ids.add(call.id)
    const value = parseUnique(call.arguments)
    if (!value || typeof value !== "object" || Array.isArray(value))
      throw new Error("Expected object arguments")
    const args = parse(value)
    if (args && typeof args === "object" && "then" in args && typeof args.then === "function") {
      void Promise.resolve(args).catch(() => {})
      throw new TypeError("Tool parsers must be synchronous")
    }
    return { id: call.id, name: call.name, args } as Parsed<T>
  })
}