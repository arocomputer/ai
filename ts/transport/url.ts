import type { Key } from "../turn.ts"

/**
 * Join a route to an API root and validate the destination before a key supplier can run. The root
 * must name a host itself, or the route could become one.
 */
export function trustedURL(root: string, path: string, key: Key) {
  const url = root.replace(/\/+$/, "") + path
  // URL.parse skips an empty host and takes the next part of the path instead.
  const target = /^\s*https?:\/\/[^\s/\\?#]/i.test(root) ? URL.parse(url) : null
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
  return { url, host: target.host }
}
