// A single bounded HTTP exchange, including at most one renewal after a 401.
import { ProviderError, } from "../turn.js";
const defaults = { request: 8 << 20, response: 16 << 20, event: 2 << 20, error: 64 << 10 };
function exceeded(kind) {
    throw new ProviderError("provider " + kind + " byte limit exceeded", 0, kind + "_limit");
}
/** Stop waiting for an asynchronous credential even if its owner cannot cancel rotation. */
async function credential(endpoint, renew, signal) {
    signal?.throwIfAborted();
    if (typeof endpoint.key === "string")
        return endpoint.key;
    const pending = endpoint.key(renew);
    if (!signal)
        return pending;
    let abort;
    const stopped = new Promise((_, reject) => {
        abort = () => reject(signal.reason);
        if (signal.aborted)
            abort();
        else
            signal.addEventListener("abort", abort, { once: true });
    });
    try {
        return await Promise.race([pending, stopped]);
    }
    finally {
        signal.removeEventListener("abort", abort);
    }
}
export async function send(endpoint, path, auth, req, body, decode) {
    const { signal } = req;
    signal?.throwIfAborted();
    if (req.maxOutput !== undefined && (!Number.isSafeInteger(req.maxOutput) || req.maxOutput < 1))
        throw new RangeError("maxOutput must be a positive integer");
    const limits = { ...defaults, ...endpoint.limits };
    for (const n of Object.values(limits))
        if (!Number.isSafeInteger(n) || n < 1)
            throw new RangeError("byte limits must be positive integers");
    const url = endpoint.baseURL.replace(/\/+$/, "") + path;
    const target = new URL(url);
    const local = ["localhost", "[::1]"].includes(target.hostname) || /^127\.\d+\.\d+\.\d+$/.test(target.hostname);
    if (target.username ||
        target.password ||
        target.search ||
        target.hash ||
        (target.protocol !== "https:" && !(target.protocol === "http:" && (local || endpoint.key === ""))))
        throw new TypeError("Use a trusted HTTPS endpoint or a local HTTP server without URL credentials");
    const start = performance.now();
    const stats = { requests: 0, requestBytes: 0, responseBytes: 0, elapsedMs: 0 };
    const onText = (delta) => {
        signal?.throwIfAborted();
        stats.firstTextMs ??= performance.now() - start;
        req.onText?.(delta);
    };
    try {
        const payload = JSON.stringify(body);
        const size = new TextEncoder().encode(payload).byteLength;
        if (size > limits.request)
            exceeded("request");
        for (let attempt = 0;; attempt++) {
            const key = await credential(endpoint, attempt > 0, signal);
            signal?.throwIfAborted();
            const headers = {
                "content-type": "application/json",
                accept: "text/event-stream",
                "user-agent": endpoint.userAgent ?? "arocomputer-ai",
                ...(key ? auth(key) : {}),
                ...(req.session ? { "x-opencode-session": req.session } : {}),
            };
            let res;
            stats.requests++;
            stats.requestBytes += size;
            try {
                res = await (endpoint.fetch ?? fetch)(url, {
                    method: "POST",
                    redirect: "error",
                    headers,
                    body: payload,
                    signal,
                });
            }
            catch (err) {
                signal?.throwIfAborted();
                throw new ProviderError("cannot reach " + target.host + (err instanceof Error ? ": " + err.message : ""));
            }
            stats.requestId = res.headers.get("x-request-id") ?? res.headers.get("request-id") ?? undefined;
            const chunks = read(res, limits, stats, signal);
            if (!res.ok) {
                const decoder = new TextDecoder();
                let text = "";
                for await (const chunk of chunks)
                    text += decoder.decode(chunk, { stream: true });
                signal?.throwIfAborted();
                if (res.status === 401 && !attempt && typeof endpoint.key === "function")
                    continue;
                const retry = res.headers.get("retry-after");
                const seconds = retry === null
                    ? NaN
                    : /^\d+$/.test(retry)
                        ? Number(retry)
                        : Math.max(0, (Date.parse(retry) - Date.now()) / 1000);
                throw decodeError(res.status, text + decoder.decode(), Number.isFinite(seconds) ? seconds : undefined);
            }
            const reply = await decode(events(chunks, limits.event), onText);
            signal?.throwIfAborted();
            if (stats.requestId)
                reply.requestId = stats.requestId;
            return reply;
        }
    }
    finally {
        stats.elapsedMs = performance.now() - start;
        req.onDiagnostics?.(stats);
    }
}
/** Count decoded bytes and cancel the body on early completion, abort or overflow. */
async function* read(res, limits, stats, signal) {
    const reader = res.body?.getReader();
    if (!reader) {
        signal?.throwIfAborted();
        return;
    }
    const cancel = () => {
        void reader.cancel().catch(() => { });
    };
    signal?.addEventListener("abort", cancel, { once: true });
    try {
        signal?.throwIfAborted();
        let received = 0;
        while (true) {
            const { done, value } = await reader.read();
            signal?.throwIfAborted();
            if (done)
                return;
            received += value.byteLength;
            stats.responseBytes += value.byteLength;
            if (stats.responseBytes > limits.response)
                exceeded("response");
            if (!res.ok && received > limits.error)
                exceeded("error");
            yield value;
        }
    }
    catch (err) {
        signal?.throwIfAborted();
        if (err instanceof ProviderError)
            throw err;
        throw new ProviderError("the response stream was interrupted");
    }
    finally {
        signal?.removeEventListener("abort", cancel);
        cancel();
        reader.releaseLock();
    }
}
function decodeError(status, text, retryAfter) {
    let message = `HTTP ${status}`;
    let code = "";
    try {
        const v = JSON.parse(text);
        const e = typeof v.error === "object" && v.error ? v.error : v;
        if (typeof e.message === "string" && e.message)
            message = e.message;
        else if (typeof v.error === "string")
            message = v.error;
        else if (typeof v.detail === "string" && v.detail)
            message = v.detail;
        code = String(e.code ?? e.type ?? "");
    }
    catch {
        if (text.trim())
            message = `HTTP ${status}: ${text.trim().slice(0, 300)}`;
    }
    return new ProviderError(message, status, code, retryAfter);
}
/** WHATWG SSE dispatch requires a blank line. EOF never flushes a pending frame. */
async function* events(chunks, limit) {
    const decoder = new TextDecoder("utf-8", { fatal: true, ignoreBOM: true });
    let event = "", line = "", data = [];
    let size = 0, cr = false, first = true;
    function decode(bytes, stream) {
        try {
            return decoder.decode(bytes, { stream });
        }
        catch {
            throw new ProviderError("invalid UTF-8 in event", 200);
        }
    }
    for await (const chunk of chunks) {
        let start = 0;
        for (let i = 0; i < chunk.length; i++) {
            const byte = chunk[i];
            if (cr && byte === 10) {
                cr = false;
                start = i + 1;
                continue;
            }
            cr = byte === 13;
            if (++size > limit)
                exceeded("event");
            if (!cr && byte !== 10)
                continue;
            line += decode(chunk.subarray(start, i), false);
            start = i + 1;
            if (first) {
                line = line.replace(/^\uFEFF/, "");
                first = false;
            }
            if (line === "") {
                size = 0;
                if (data.length) {
                    const text = data.join("\n");
                    if (text === "[DONE]")
                        return;
                    let value;
                    try {
                        value = JSON.parse(text);
                    }
                    catch {
                        throw new ProviderError("invalid event data", 200);
                    }
                    if (!value || typeof value !== "object" || Array.isArray(value))
                        throw new ProviderError("invalid event data", 200);
                    yield { event, data: value };
                }
                event = "";
                data = [];
            }
            else if (line.startsWith("event:"))
                event = line.slice(6).trim();
            else if (line === "data")
                data.push("");
            else if (line.startsWith("data:"))
                data.push(line.slice(5).replace(/^ /, ""));
            line = "";
        }
        if (start < chunk.length)
            line += decode(chunk.subarray(start), true);
    }
    if (size || line || data.length)
        throw new ProviderError("truncated event data", 200);
}
