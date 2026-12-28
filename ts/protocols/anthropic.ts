// Anthropic Messages replays signed thinking blocks and groups tool results into user turns.
import { failure, interrupted, send, type Stream } from "../transport/sse.ts"
import { isObject } from "../transport/json.ts"
import { parseUnique } from "../transport/json.ts"
import { result, invalid } from "./result.ts"
import { describe, type Rejects } from "../schema.ts"
import {
  ProviderError,
  type Call,
  type Endpoint,
  type Message,
  type Provider,
  type Reply,
} from "../turn.ts"

const limits = new Set([
  "minimum",
  "maximum",
  "exclusiveMinimum",
  "exclusiveMaximum",
  "multipleOf",
  "minLength",
  "maxLength",
  "maxItems",
])
const formats = new Set("date-time time date duration email hostname uri ipv4 ipv6 uuid".split(" "))

/** Claude compiles a strict schema into a grammar, and answers these keywords with HTTP 400. */
const rejects: Rejects = (keyword, value) => {
  if (keyword === "format") return !formats.has(String(value))
  if (keyword === "minItems") return Number(value) > 1
  // Lookarounds, word boundaries and backreferences.
  if (keyword === "pattern") return /\(\?|\\[bB1-9]/.test(String(value))
  return limits.has(keyword)
}

export function anthropic(endpoint: Endpoint): Provider {
  return {
    async generate(req) {
      let system = req.instructions
      if (req.schema && !req.strict) system += `\n\nThe required schema:\n${JSON.stringify(describe(req.schema))}`
      const body: Record<string, unknown> = {
        model: req.model,
        max_tokens: req.maxTokens ?? 32000,
        stream: true,
        messages: encode(req.messages),
      }
      const format = req.schema && req.strict && { type: "json_schema", schema: describe(req.schema, true, rejects) }
      if (format || req.effort)
        body.output_config = { ...(format ? { format } : {}), ...(req.effort ? { effort: req.effort } : {}) }
      if (system) body.system = [{ type: "text", text: system, cache_control: { type: "ephemeral" } }]
      // Opus 4.6 to 4.8 think only when asked. Later models always accept adaptive thinking.
      if (req.effort) body.thinking = { type: "adaptive" }
      if (req.tools.length)
        body.tools = req.tools.map((t) => ({
          name: t.name,
          description: t.description,
          input_schema: describe(t.schema),
        }))
      const choice = req.choice
      if (choice && req.tools.length)
        body.tool_choice =
          typeof choice === "object"
            ? { type: "tool", name: choice.name, disable_parallel_tool_use: true }
            : { type: choice === "required" ? "any" : choice }
      return send(
        endpoint,
        "/messages",
        (key) => ({ "x-api-key": key, "anthropic-version": "2023-06-01" }),
        req,
        body,
        decode,
      )
    },
  }
}

type Turn = { role: "user" | "assistant"; content: any[] }

function encode(messages: Message[]): Turn[] {
  const turns: Turn[] = []
  const add = (role: Turn["role"], blocks: any[]) => {
    const last = turns.at(-1)
    if (last?.role === role) last.content.push(...blocks)
    else turns.push({ role, content: blocks })
  }
  for (const m of messages) {
    if (m.role === "user") add("user", [{ type: "text", text: m.text }])
    else if (m.role === "tool") add("user", [{ type: "tool_result", tool_use_id: m.id, content: m.output }])
    else if (m.native?.protocol === "anthropic") add("assistant", [...m.native.items])
    else
      add("assistant", [
        ...(m.text ? [{ type: "text", text: m.text }] : []),
        ...m.calls.map((c) => ({ type: "tool_use", id: c.id, name: c.name, input: parse(c.arguments) })),
      ])
  }
  // Mark a copy: a replayed block belongs to the caller's transcript.
  const content = turns.at(-1)?.content
  const last = content?.pop()
  if (last) content?.push({ ...last, cache_control: { type: "ephemeral" } })
  return turns
}

function parse(args: string): unknown {
  try {
    const v = JSON.parse(args)
    return v && typeof v === "object" && !Array.isArray(v) ? v : {}
  } catch {
    return {}
  }
}

async function decode(events: Stream, onText?: (delta: string) => void): Promise<Reply> {
  const blocks: any[] = []
  const json: string[] = []
  const open = new Set<number>()
  let model: string | undefined
  const usage: Record<string, number> = {}
  let stop = ""
  let repeated = false
  for await (const { data, raw } of events) {
    if (
      (data.index !== undefined ||
        (typeof data.type === "string" && data.type.startsWith("content_block_"))) &&
      (!Number.isSafeInteger(data.index) || data.index < 0 || data.index > 4095)
    )
      throw new ProviderError("invalid block index", { status: 200 })
    if (stop && typeof data.type === "string" && data.type.startsWith("content_block_"))
      invalid("content after stop reason")
    switch (data.type) {
      case "message_start":
        model = data.message?.model
        Object.assign(usage, data.message?.usage)
        break
      case "content_block_start": {
        const block = data.content_block
        if (data.index !== blocks.length || typeof block?.type !== "string" || !block.type)
          invalid("invalid block start")
        if (block.type === "text") {
          if (typeof block.text !== "string") invalid("invalid initial text")
          if (block.text) onText?.(block.text)
        }
        // Parsing the event kept only the last of any repeated argument.
        if (block.type === "tool_use") {
          try {
            parseUnique(raw)
          } catch {
            repeated = true
          }
        }
        open.add(data.index)
        blocks.push({ ...block })
        json.push("")
        break
      }
      case "content_block_delta": {
        const b = blocks[data.index]
        const d = data.delta ?? {}
        if (!open.has(data.index)) invalid("delta outside of open block")
        if (d.type === "text_delta") {
          if (b.type !== "text" || typeof d.text !== "string") invalid("invalid text delta")
          b.text = (b.text ?? "") + d.text
          onText?.(d.text)
        } else if (d.type === "input_json_delta") {
          if (b.type !== "tool_use" || typeof d.partial_json !== "string") invalid("invalid tool delta")
          if (b.input !== undefined && (!isObject(b.input) || Object.keys(b.input).length))
            invalid("conflicting initial and streamed tool input")
          json[data.index] += d.partial_json
        } else if (d.type === "thinking_delta") b.thinking = (b.thinking ?? "") + d.thinking
        else if (d.type === "signature_delta") b.signature = (b.signature ?? "") + d.signature
        break
      }
      case "content_block_stop": {
        if (!open.delete(data.index)) invalid("unexpected block stop")
        const b = blocks[data.index]
        if (b.type === "tool_use" && json[data.index]) b.input = parse(json[data.index])
        break
      }
      case "message_delta":
        if (stop) invalid("unexpected message after stop reason")
        if (data.delta?.stop_reason) stop = data.delta.stop_reason
        Object.assign(usage, data.usage)
        break
      case "error":
        throw failure("the provider reported an error", 200, data.error?.type, data.error?.message)
      case "message_stop": {
        if (open.size) invalid("unfinished content block")
        if (repeated && stop === "tool_use") invalid("duplicate JSON key in tool input")
        if (
          ![
            "end_turn",
            "tool_use",
            "stop_sequence",
            "max_tokens",
            "refusal",
            "pause_turn",
            "model_context_window_exceeded",
          ].includes(stop)
        )
          invalid("missing or unknown Messages stop reason")
        const text = blocks
          .filter((b) => b.type === "text")
          .map((b) => b.text ?? "")
          .join("")
        const calls: Call[] = blocks.flatMap((b, i) =>
          b.type === "tool_use"
            ? [{ id: b.id, name: b.name, arguments: json[i] || JSON.stringify(b.input) }]
            : [],
        )
        if (
          (stop === "tool_use" && !calls.length) ||
          (["end_turn", "stop_sequence"].includes(stop) && calls.length)
        )
          invalid("inconsistent Messages stop reason")
        const incomplete = ["end_turn", "tool_use", "stop_sequence"].includes(stop)
          ? undefined
          : stop === "max_tokens"
            ? "max_output_tokens"
            : stop
        return result({
          text,
          calls,
          stop,
          model,
          incomplete,
          native: { protocol: "anthropic", items: blocks },
          input: usage.input_tokens,
          output: usage.output_tokens,
          cached: usage.cache_read_input_tokens,
          cacheWrite: usage.cache_creation_input_tokens ?? 0,
        })
      }
    }
  }
  interrupted()
}
