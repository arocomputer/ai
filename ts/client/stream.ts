// A single consumer reads provisional text while the validated reply settles beside it.
import type { Reply, Request, Turn } from "../turn.ts"

/** Text as it arrives, for one loop. Breaking the loop cancels the request and rejects `reply`. */
export type Stream = AsyncGenerator<string, void, void> & { readonly reply: Promise<Reply> }

/** Start the request and coalesce text the consumer hasn't read yet. */
export function stream(
  generate: (input: Turn & Pick<Request, "onText">) => Promise<Reply>,
  input: Turn,
): Stream {
  const stop = new AbortController()
  const signal = input.signal ? AbortSignal.any([input.signal, stop.signal]) : stop.signal
  let wake = Promise.withResolvers<void>()
  let unread = ""
  let settled = false
  const reply = generate({
    ...input,
    signal,
    onText(delta) {
      unread += delta
      wake.resolve()
    },
  }).finally(() => {
    settled = true
    wake.resolve()
  })
  // The loop throws the same failure, so a caller who reads only the text has already seen it.
  reply.catch(() => {})
  async function* text() {
    while (!settled || unread) {
      if (!unread) await wake.promise
      signal.throwIfAborted()
      if (unread) {
        const delta = unread
        unread = ""
        wake = Promise.withResolvers<void>()
        yield delta
      }
    }
    await reply
    signal.throwIfAborted()
  }
  const loop = text()
  const end = loop.return.bind(loop)
  const fail = loop.throw.bind(loop)
  // A generator closed before its first read runs none of its code, so cancel from outside it.
  const cancel = () => {
    if (!settled) stop.abort()
  }
  return Object.assign(loop, {
    reply,
    return(value: void | PromiseLike<void>) {
      cancel()
      return end(value)
    },
    throw(error: unknown) {
      cancel()
      return fail(error)
    },
  })
}
