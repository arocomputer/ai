// Optional retry policy for callers that can replay an entire turn.
import { ProviderError } from "./turn.js";
const defaultPolicy = { budget: 60_000, slow: 20_000 };
/** Honor Retry-After within the time budget. Never replay text already delivered to a caller. */
export function withRetries(p, onRetry, policy = defaultPolicy) {
    const attempts = policy.maxAttempts ?? 4;
    if (!Number.isSafeInteger(attempts) ||
        attempts < 1 ||
        ![policy.slow, policy.budget].every((n) => Number.isFinite(n) && n >= 0))
        throw new RangeError("invalid retry policy");
    return {
        async complete(req) {
            const start = Date.now();
            let delivered = false;
            const { onText } = req;
            const input = { ...req };
            if (onText)
                input.onText = (delta) => {
                    delivered = true;
                    onText(delta);
                };
            for (let attempt = 1;; attempt++) {
                req.signal?.throwIfAborted();
                const began = Date.now();
                try {
                    return await p.complete(input);
                }
                catch (err) {
                    if (attempt >= attempts ||
                        delivered ||
                        !(err instanceof ProviderError) ||
                        !transient(err) ||
                        req.signal?.aborted)
                        throw err;
                    const wait = err.retryAfter !== undefined ? err.retryAfter * 1000 : Math.min(2 ** (attempt - 1) * 1000, 30_000);
                    if (Date.now() - began > policy.slow || Date.now() - start + wait > policy.budget)
                        throw err;
                    onRetry?.(attempt, err);
                    await sleep(wait, req.signal);
                }
            }
        },
    };
}
/** Stream errors can arrive after HTTP 200. Only some provider codes are transient. */
function transient(e) {
    if (e.code.endsWith("_limit") && e.status === 0)
        return false;
    if (e.code.startsWith("subscription_sharing_"))
        return e.code.endsWith("_unavailable");
    if (e.status === 200)
        return /overloaded|server_error|rate_limit|timeout/i.test(e.code);
    return e.status === 0 || e.status === 408 || e.status === 429 || e.status >= 500;
}
function sleep(ms, signal) {
    return new Promise((resolve, reject) => {
        if (signal?.aborted)
            return reject(signal.reason);
        const abort = () => {
            clearTimeout(timer);
            reject(signal?.reason);
        };
        const timer = setTimeout(() => {
            signal?.removeEventListener("abort", abort);
            resolve();
        }, ms);
        signal?.addEventListener("abort", abort, { once: true });
    });
}
/** True when an error says the conversation no longer fits the model's context window. */
export function overflowed(err) {
    if (!(err instanceof ProviderError))
        return false;
    if (err.code === "context_length_exceeded")
        return true;
    return (err.status === 400 &&
        /context (length|window)|too long|maximum context|too many tokens|exceeds? the (model|context)/i.test(err.message));
}
