/** Reject duplicate object keys before a validator sees only the last value. */
export function parseUnique(json: string): unknown {
  const value: unknown = JSON.parse(json)
  const objects: Set<string>[] = []
  for (const [token] of json.matchAll(/[{}]|"(?:[^"\\]|\\.)*"(?:\s*:)?/g)) {
    if (token === "{") objects.push(new Set())
    else if (token === "}") objects.pop()
    else if (token.endsWith(":")) {
      const name = JSON.parse(token.slice(0, -1))
      const keys = objects.at(-1)!
      if (keys.has(name)) throw new Error("Duplicate JSON key")
      keys.add(name)
    }
  }
  return value
}
