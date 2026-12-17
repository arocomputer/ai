// Chat Completions delivers tool calls in fragments keyed by index.
import { send } from "./stream.js";
import { result, invalid } from "./result.js";
import { ProviderError, } from "../turn.js";
export function chat(endpoint) {
    return {
        async complete(req) {
            const body = {
                model: req.model,
                messages: [
                    ...(req.instructions ? [{ role: "system", content: req.instructions }] : []),
                    ...req.messages.map(encode),
                ],
                stream: true,
                stream_options: { include_usage: true },
            };
            if (req.effort)
                body.reasoning_effort = req.effort;
            if (req.maxOutput)
                body.max_tokens = req.maxOutput;
            if (req.tools.length)
                body.tools = req.tools.map((t) => ({
                    type: "function",
                    function: { name: t.name, description: t.description, parameters: t.parameters },
                }));
            if (req.schema)
                body.response_format = {
                    type: "json_schema",
                    json_schema: { name: "answer", schema: req.schema, ...(req.strictSchema ? { strict: true } : {}) },
                };
            return send(endpoint, "/chat/completions", (key) => ({ authorization: `Bearer ${key}` }), req, body, decode);
        },
    };
}
function encode(m) {
    switch (m.role) {
        case "user":
            return { role: "user", content: m.text };
        case "tool":
            return { role: "tool", tool_call_id: m.id, content: m.output };
        case "assistant":
            return {
                role: "assistant",
                content: m.text || null,
                ...(m.calls.length
                    ? {
                        tool_calls: m.calls.map((c) => ({
                            id: c.id,
                            type: "function",
                            function: { name: c.name, arguments: c.arguments },
                        })),
                    }
                    : {}),
            };
    }
}
async function decode(events, onText) {
    let text = "";
    const parts = [];
    let finish = "";
    let model, input, output, cached;
    let refusal = false;
    for await (const { data } of events) {
        if (data.error)
            throw new ProviderError(data.error.message || "the provider reported an error", 200, String(data.error.code ?? data.error.type ?? ""));
        model = data.model ?? model;
        if (data.usage) {
            input = data.usage.prompt_tokens ?? input;
            output = data.usage.completion_tokens ?? output;
            cached = data.usage.prompt_tokens_details?.cached_tokens ?? cached;
        }
        const choice = data.choices?.[0];
        if (!choice)
            continue;
        if (data.choices.length !== 1 || (choice.index ?? 0) !== 0)
            invalid("unexpected Chat choice");
        if (finish)
            invalid("choice after terminal event");
        const delta = choice.delta ?? {};
        if (delta.refusal)
            refusal = true;
        if (delta.function_call)
            invalid("legacy function call is unsupported");
        if (typeof delta.content === "string") {
            text += delta.content;
            onText?.(delta.content);
        }
        for (const t of delta.tool_calls ?? []) {
            const i = t.index ?? parts.length;
            if (!Number.isSafeInteger(i) || i < 0 || i > 4095)
                throw new ProviderError("invalid tool index", 200);
            const p = (parts[i] ??= { id: "", name: "", arguments: "" });
            if (t.type && t.type !== "function")
                invalid("unsupported tool call type");
            if (t.id && p.id && t.id !== p.id)
                invalid("conflicting tool call IDs");
            if (t.id)
                p.id = t.id;
            if ((t.function?.name != null && typeof t.function.name !== "string") ||
                (t.function?.arguments != null && typeof t.function.arguments !== "string"))
                invalid("invalid tool fragment");
            if (t.function?.name)
                p.name += t.function.name;
            if (t.function?.arguments)
                p.arguments += t.function.arguments;
        }
        if (choice.finish_reason)
            finish = choice.finish_reason;
    }
    if (!finish)
        invalid("the response stream ended before the response completed");
    if (!["stop", "tool_calls", "length", "content_filter"].includes(finish))
        invalid("unknown Chat finish reason");
    const calls = parts.filter(Boolean);
    if (calls.length !== parts.length)
        invalid("missing tool index");
    if (finish === "tool_calls" && !calls.length)
        invalid("missing tool calls");
    return result({
        text,
        calls,
        stop: finish,
        input,
        output,
        cached,
        model,
        incomplete: refusal
            ? "refusal"
            : finish === "length"
                ? "max_output_tokens"
                : finish === "content_filter"
                    ? finish
                    : undefined,
    });
}
