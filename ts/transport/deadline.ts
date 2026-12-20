// Compose caller cancellation with a deadline that can be cleared or restarted.
import { ProviderError } from "../turn.ts"

export function duration(ms: number | undefined) {
  if (ms !== undefined && (!Number.isInteger(ms) || ms < 1 || ms > 2_147_483_647))
    throw new RangeError("timeouts must be positive milliseconds up to 2147483647")
  return ms
}

export function deadline(parent?: AbortSignal) {
  const controller = new AbortController()
  let timer: ReturnType<typeof setTimeout> | undefined
  function clear() {
    clearTimeout(timer)
    timer = undefined
  }
  function start(ms?: number, phase?: "first_byte" | "idle") {
    clear()
    if (ms === undefined) return
    timer = setTimeout(() => {
      controller.abort(
        phase
          ? new ProviderError("provider " + phase.replace("_", " ") + " timeout", { code: phase + "_timeout" })
          : new DOMException("Turn deadline exceeded", "TimeoutError"),
      )
    }, ms)
  }
  return {
    signal: parent ? AbortSignal.any([parent, controller.signal]) : controller.signal,
    start,
    clear,
  }
}

/** Release a late response when a custom transport ignores the abort signal. */
export async function waitForResponse(pending: Promise<Response>, signal?: AbortSignal) {
  try {
    return await waitFor(pending, signal)
  } catch (error) {
    if (signal?.aborted) void pending.then((res) => res.body?.cancel()).catch(() => {})
    throw error
  }
}

/** Stop waiting even if a credential supplier or custom fetch ignores cancellation. */
export async function waitFor<T>(pending: Promise<T>, signal?: AbortSignal) {
  if (!signal) return pending
  const stopped = Promise.withResolvers<never>()
  const abort = () => stopped.reject(signal.reason)
  if (signal.aborted) abort()
  else signal.addEventListener("abort", abort, { once: true })
  try {
    return await Promise.race([pending, stopped.promise])
  } finally {
    signal.removeEventListener("abort", abort)
  }
}
