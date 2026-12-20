// Accept validators that follow Standard Schema, such as Zod and ArkType, without importing one.
import { isObject } from "./transport/json.ts"

type Issue = {
  readonly message: string
  readonly path?: readonly (PropertyKey | { readonly key: PropertyKey })[]
}
type Result<T> = { readonly value: T; readonly issues?: undefined } | { readonly issues: readonly Issue[] }

/** A validator that also describes itself as JSON Schema. See https://standardschema.dev/json-schema. */
export type Schema<T = unknown> = {
  readonly "~standard": {
    readonly validate: (value: unknown) => Result<T> | Promise<Result<T>>
    readonly jsonSchema: {
      readonly input: (options: { readonly target: "draft-2020-12" }) => Record<string, unknown>
    }
  }
}

/** JSON Schema written by hand. It needs a parser beside it, because Ai doesn't validate against it. */
export type JSONSchema =
  | { [keyword: string]: unknown; "~standard"?: never }
  // Schemas typed as an interface have no index signature.
  | (object & { "~standard"?: never })

export function standard(schema: object): schema is Schema {
  return "~standard" in schema
}

/** Says which JSON Schema keywords a provider answers with an error. */
export type Rejects = (keyword: string, value: unknown) => boolean

/**
 * The JSON Schema to send. It describes what the model writes, before any transform. Plain JSON
 * Schema passes through unchanged. A strict validator schema is adapted to what providers accept:
 * the validator still enforces the original.
 */
export function describe(schema: object, strict = false, rejects?: Rejects): object {
  if (!standard(schema)) return schema
  const convert = schema["~standard"].jsonSchema?.input
  if (!convert) throw new TypeError("This schema can't describe itself as JSON Schema")
  const { $schema: _, ...json } = convert({ target: "draft-2020-12" })
  return strict ? adapt(json, rejects) : json
}

/** Forbid extra fields, prefer anyOf to oneOf and turn rejected keywords into a description. */
function adapt(node: Record<string, unknown>, rejects: Rejects = () => false, close = true): Record<string, unknown> {
  const visit = (value: unknown, open = !close) => (isObject(value) ? adapt(value, rejects, !open) : value)
  const { oneOf, ...rest } = node
  const out: Record<string, unknown> = oneOf && !rest.anyOf ? { ...rest, anyOf: oneOf } : { ...node }
  for (const key of ["properties", "$defs"]) {
    const fields = out[key]
    if (isObject(fields))
      out[key] = Object.fromEntries(Object.entries(fields).map(([name, field]) => [name, visit(field)]))
  }
  // Closing any object inside an intersection could forbid a field that another part requires.
  for (const key of ["anyOf", "oneOf", "allOf", "prefixItems"]) {
    const list = out[key]
    if (Array.isArray(list)) out[key] = list.map((part) => visit(part, !close || key === "allOf"))
  }
  if (out.items) out.items = visit(out.items)
  if (close && out.properties && out.additionalProperties === undefined) out.additionalProperties = false
  const notes: string[] = []
  for (const [keyword, value] of Object.entries(out)) {
    if (!rejects(keyword, value)) continue
    delete out[keyword]
    // Libraries bound every integer to the safe range, which tells the model nothing.
    if (Math.abs(Number(value)) !== Number.MAX_SAFE_INTEGER) notes.push(keyword + ": " + JSON.stringify(value))
  }
  if (notes.length) out.description = [out.description, `{${notes.join(", ")}}`].filter(Boolean).join(" ")
  return out
}

/** Validate a value, or throw an error that names each field that failed. */
export function check<T>(schema: Schema<T>, value: unknown): T | Promise<T> {
  const result = schema["~standard"].validate(value)
  // A validator's promise can come from another JavaScript context, where instanceof fails.
  return "then" in result ? Promise.resolve(result).then(unwrap) : unwrap(result)
}

function unwrap<T>(result: Result<T>): T {
  if (!result.issues) return result.value
  const problems = result.issues.map(({ message, path = [] }) => {
    const field = path.map((part) => String(typeof part === "object" ? part.key : part)).join(".")
    return field ? field + ": " + message : message
  })
  throw new Error(problems.join("; ") || "Invalid value")
}