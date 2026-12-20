// Optional retry policy for callers that can replay an entire turn.
import { ProviderError, type Provider } from "../turn.ts"

/** How long retries may take in total, and how slow a failed attempt may be and still be retried. */
export type RetryPolicy = { budget: number; slow: number; maxAttempts?: number }

const defaultPolicy: RetryPolicy = { budget: 60_000, slow: 20_000 }

/** Honor Retry-After within the time budget. Never replay text already delivered to a caller. */
export function withRetries(
  p: Provider,
  onRetry?: (attempt: number, err: ProviderError) => void,
  options: Partial<RetryPolicy> = {},
): Provider {
  const policy = { ...defaultPolicy, ...options }
  const attempts = policy.maxAttempts ?? 4
  if (
    !Number.isSafeInteger(attempts) ||
    attempts < 1 ||
    ![policy.slow, policy.budget].every((n) => Number.isFinite(n) && n >= 0)
  )
    throw new RangeError("invalid retry policy")
  return {
    async complete(req) {
      const start = performance.now()
      let delivered = false
      const { onText } = req
      const input = { ...req }
      if (onText)
        input.onText = (delta) => {
          delivered = true
          onText(delta)
        }
      for (let attempt = 1; ; attempt++) {
        req.signal?.throwIfAborted()
        const began = performance.now()
        try {
          return await p.complete(input)
        } catch (err) {
          if (
            attempt >= attempts ||
            delivered ||
            !(err instanceof ProviderError) ||
            !transient(err) ||
            req.signal?.aborted
          )
            throw err
          // Spread out our own backoff so clients that failed together don't return together.
          const backoff = Math.min(2 ** (attempt - 1) * 1000, 30_000) * (0.5 + Math.random() / 2)
          const wait = err.retryAfter !== undefined ? err.retryAfter * 1000 : backoff
          if (
            performance.now() - began > policy.slow ||
            performance.now() - start + wait > policy.budget ||
            wait > 2_147_483_647
          )
            throw err
          req.onRetry?.({ attempt, delayMs: wait, status: err.status, code: err.code })
          onRetry?.(attempt, err)
          await sleep(wait, req.signal)
          if (performance.now() - start > policy.budget) throw err
        }
      }
    },
  }
}

/** Stream errors can arrive after HTTP 200. Only some provider codes are transient. */
function transient(e: ProviderError): boolean {
  if (e.code.endsWith("_limit") && e.status === 0) return false
  if (e.code.startsWith("subscription_sharing_")) return e.code.endsWith("_unavailable")
  if (["insufficient_quota", "billing_hard_limit_reached"].includes(e.code)) return false
  if (e.status === 200) return /overloaded|server_error|rate_limit|timeout/i.test(e.code)
  return e.status === 0 || e.status === 408 || e.status === 429 || e.status >= 500
}

function sleep(ms: number, signal?: AbortSignal): Promise<void> {
  return new Promise((resolve, reject) => {
    if (signal?.aborted) return reject(signal.reason)
    const abort = () => {
      clearTimeout(timer)
      reject(signal?.reason)
    }
    const timer = setTimeout(() => {
      signal?.removeEventListener("abort", abort)
      resolve()
    }, ms)
    signal?.addEventListener("abort", abort, { once: true })
  })
}

/** True when an error says the conversation no longer fits the model's context window. */
export function overflowed(err: unknown): boolean {
  if (!(err instanceof ProviderError)) return false
  if (err.code === "context_length_exceeded") return true
  if (err.status !== 400) return false
  const message = err.detail ?? err.message
  return (
    /\bmaximum context length\b|\bcontext (?:length|window) (?:is )?exceeded\b/i.test(message) ||
    /\bexceeds? (?:the )?(?:model['’]s )?(?:maximum )?context (?:length|window)\b/i.test(message) ||
    /\b(?:input|prompt|conversation|messages?) (?:is |are )?too long\b/i.test(message) ||
    /\btoo many tokens (?:in|for) (?:the )?(?:prompt|input|conversation)\b/i.test(message)
  )
}
