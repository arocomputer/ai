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
  const stream = client.stream(turn)
  for await (const delta of stream) text += delta
  return { text, reply: await stream.reply }
}
