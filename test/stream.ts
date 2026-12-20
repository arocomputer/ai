import type { Client, Turn } from "../ts/index.ts"

/** Emit one byte at a time, including across multi-byte characters. */
export function stream(...events: object[]): Response {
  const data = events.map((e) => `data: ${JSON.stringify(e)}\r\n\r\n`).join("")
  return new Response(
    new ReadableStream({
      start(controller) {
        for (const byte of new TextEncoder().encode(data)) controller.enqueue(Uint8Array.of(byte))
        controller.close()
      },
    }),
  )
}

/** Collect the text a client streams, then its validated reply. */
export async function read(client: Client, turn: Turn) {
  let text = ""
  for await (const event of client.stream(turn)) {
    if (event.type === "done") return { text, reply: event.reply }
    text += event.text
  }
  throw new Error("The stream ended without a reply")
}
