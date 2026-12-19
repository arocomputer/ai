// A single consumer sees provisional text followed by the validated turn.
import type { Response, Turn } from "../turn.ts"

export type StreamEvent = { type: "text"; text: string } | { type: "done"; response: Response }

/** Coalesce unread deltas. Breaking the loop cancels the request. */
export async function* streamTurn(
  complete: (input: Turn) => Promise<Response>,
  input: Omit<Turn, "onText">,
): AsyncGenerator<StreamEvent> {
  const stop = new AbortController()
  const signal = input.signal ? AbortSignal.any([input.signal, stop.signal]) : stop.signal
  let wake = Promise.withResolvers<void>()
  let text = ""
  let settled = false
  const outcome = complete({
    ...input,
    signal,
    onText(delta) {
      text += delta
      wake.resolve()
    },
  })
    .then(
      (response) => ({ response }),
      (error: unknown) => ({ error }),
    )
    .finally(() => {
      settled = true
      wake.resolve()
    })
  try {
    while (!settled || text) {
      if (!text) await wake.promise
      signal.throwIfAborted()
      if (text) {
        const delta = text
        text = ""
        wake = Promise.withResolvers<void>()
        yield { type: "text", text: delta }
      }
    }
    const result = await outcome
    signal.throwIfAborted()
    if ("error" in result) throw result.error
    yield { type: "done", response: result.response }
  } finally {
    if (!settled) stop.abort()
  }
}
