// Bind only to loopback and close pooled connections even when a check fails.
import { once } from "node:events"
import { createServer, type RequestListener } from "node:http"

export async function listen(handle: RequestListener) {
  const server = createServer(handle)
  server.listen(0, "127.0.0.1")
  await once(server, "listening")
  const address = server.address()
  if (!address || typeof address === "string") throw new Error("Missing TCP address")
  return {
    baseURL: "http://127.0.0.1:" + address.port + "/v1",
    async close() {
      const closed = once(server, "close")
      server.close()
      server.closeAllConnections()
      await closed
    },
  }
}

export function frame(content: string, final = false) {
  const choice = { delta: { content }, finish_reason: final ? "stop" : null }
  const usage = final
    ? { prompt_tokens: 12, completion_tokens: 4, prompt_tokens_details: { cached_tokens: 2 } }
    : undefined
  return "data: " + JSON.stringify({ choices: [choice], usage }) + "\r\n\r\n"
}
