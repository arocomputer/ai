import type { Key } from "../turn.ts"

/** Validate the destination before a key supplier can run. */
export function trustedURL(url: string, key: Key) {
  const target = URL.parse(url)
  if (!target) throw new TypeError("Invalid base URL")
  const local =
    ["localhost", "[::1]"].includes(target.hostname) || /^127\.\d+\.\d+\.\d+$/.test(target.hostname)
  if (
    target.username ||
    target.password ||
    target.search ||
    target.hash ||
    (target.protocol !== "https:" && !(target.protocol === "http:" && (local || key === "")))
  )
    throw new TypeError("Use a trusted HTTPS endpoint or a local HTTP server without URL credentials")
  return target
}
