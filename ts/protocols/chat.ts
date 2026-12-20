// Chat Completions delivers tool calls in fragments keyed by index.
import { endpoints } from "../providers/endpoints.ts"
import { failure, interrupted, send, type Stream } from "../transport/sse.ts"
import { result, invalid } from "./result.ts"
import { describe } from "../schema.ts"
import {
  ProviderError,
  type Call,
  type Endpoint,
  type Message,
  type Provider,
  type Reply,
} from "../turn.ts"

export function chat(endpoint: Endpoint): Provider {
  const google = endpoint.baseURL.replace(/\/+$/, "") === endpoints.google
  return {
    async generate(req) {
      const body: Record<string, unknown> = {
        model: req.model,
        messages: [
          ...(req.instructions ? [{ role: "system", content: req.instructions }] : []),
          ...req.messages.map((message) => encode(message, google)),
        ],
        stream: true,
        stream_options: { include_usage: true },
      }
      if (req.effort) body.reasoning_effort = req.effort
      if (req.maxTokens) body.max_tokens = req.maxTokens
      if (req.tools.length)
        body.tools = req.tools.map((t) => ({
          type: "function",
          function: { name: t.name, description: t.description, parameters: describe(t.schema) },
        }))
      const choice = req.choice
      if (choice && req.tools.length) {
        if (typeof choice === "string") body.tool_choice = choice
        else {
          body.tool_choice = { type: "function", function: { name: choice.name } }
          body.parallel_tool_calls = false
        }
      }
      if (req.schema)
        body.response_format = {
          type: "json_schema",
          json_schema: { name: "answer", schema: describe(req.schema, req.strict), ...(req.strict ? { strict: true } : {}) },
        }
      return send(
        endpoint,
        "/chat/completions",
        (key) => ({ authorization: `Bearer ${key}` }),
        req,
        body,
        (events, onText) => decode(events, onText, google),
      )
    },
  }
}

function encode(m: Message, google: boolean): unknown {
  switch (m.role) {
    case "user":
      return { role: "user", content: m.text }
    case "tool":
      return { role: "tool", tool_call_id: m.id, content: m.output }
    case "assistant": {
      const signatures = new Map<string, string>()
      if (google && m.native?.protocol === "chat") {
        for (const item of m.native.items) {
          if (
            item &&
            typeof item === "object" &&
            "id" in item &&
            typeof item.id === "string" &&
            "signature" in item &&
            typeof item.signature === "string"
          )
            signatures.set(item.id, item.signature)
        }
      }
      return {
        role: "assistant",
        content: m.text || null,
        ...(m.calls.length
          ? {
              tool_calls: m.calls.map((c) => ({
                id: c.id,
                type: "function",
                ...(signatures.has(c.id)
                  ? { extra_content: { google: { thought_signature: signatures.get(c.id) } } }
                  : {}),
                function: { name: c.name, arguments: c.arguments },
              })),
            }
          : {}),
      }
    }
  }
}

async function decode(
  events: Stream,
  onText: ((delta: string) => void) | undefined,
  google: boolean,
): Promise<Reply> {
  const signatures = new Map<number, string>()
  let text = ""
  const parts: { id: string; name: string; arguments: string }[] = []
  let finish = ""
  let model: string | undefined,
    input: number | undefined,
    output: number | undefined,
    cached: number | undefined
  let refusal = false
  for await (const { data } of events) {
    if (data.error)
      throw failure(
        "the provider reported an error",
        200,
        data.error.code ?? data.error.type,
        data.error.message,
      )
    model = data.model ?? model
    if (data.usage) {
      input = data.usage.prompt_tokens ?? input
      output = data.usage.completion_tokens ?? output
      cached = data.usage.prompt_tokens_details?.cached_tokens ?? cached
    }
    const choice = data.choices?.[0]
    if (!choice) continue
    if (data.choices.length !== 1 || (choice.index ?? 0) !== 0) invalid("unexpected Chat choice")
    if (finish) invalid("choice after terminal event")
    const delta = choice.delta ?? {}
    if (delta.refusal) refusal = true
    if (delta.function_call) invalid("legacy function call is unsupported")
    if (delta.content != null) {
      if (typeof delta.content !== "string") invalid("invalid Chat text delta")
      text += delta.content
      onText?.(delta.content)
    }
    if (delta.tool_calls != null && !Array.isArray(delta.tool_calls)) invalid("invalid tool fragments")
    for (const t of delta.tool_calls ?? []) {
      if (!t || typeof t !== "object") invalid("invalid tool fragment")
      const i = t.index ?? parts.length
      if (!Number.isSafeInteger(i) || i < 0 || i > 4095)
        throw new ProviderError("invalid tool index", { status: 200 })
      const p = (parts[i] ??= { id: "", name: "", arguments: "" })
      const signature = t.extra_content?.google?.thought_signature
      if (google && signature != null) {
        if (
          typeof signature !== "string" ||
          !signature ||
          (signatures.has(i) && signatures.get(i) !== signature)
        )
          invalid("invalid tool signature")
        signatures.set(i, signature)
      }
      if (t.type && t.type !== "function") invalid("unsupported tool call type")
      if (t.id && p.id && t.id !== p.id) invalid("conflicting tool call IDs")
      if (t.id) p.id = t.id
      if (
        (t.function?.name != null && typeof t.function.name !== "string") ||
        (t.function?.arguments != null && typeof t.function.arguments !== "string")
      )
        invalid("invalid tool fragment")
      if (t.function?.name) p.name += t.function.name
      if (t.function?.arguments) p.arguments += t.function.arguments
    }
    if (choice.finish_reason) finish = choice.finish_reason
  }
  if (!finish) interrupted()
  if (!["stop", "tool_calls", "length", "content_filter"].includes(finish))
    invalid("unknown Chat finish reason")
  const calls: Call[] = parts.filter(Boolean)
  if (calls.length !== parts.length) invalid("missing tool index")
  if (finish === "tool_calls" && !calls.length) invalid("missing tool calls")
  if (finish === "stop" && calls.length && !refusal) invalid("tool calls with a text stop")
  return result({
    text,
    calls,
    native: signatures.size
      ? {
          protocol: "chat",
          items: Array.from(signatures, ([i, signature]) => ({ id: calls[i].id, signature })),
        }
      : undefined,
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
  })
}
