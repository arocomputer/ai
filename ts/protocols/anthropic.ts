// Anthropic Messages replays signed thinking blocks and groups tool results into user turns.
import { interrupted, send, type Stream } from "../transport/sse.ts"
import { isObject } from "../transport/json.ts"
import { result, invalid } from "./result.ts"
import {
  ProviderError,
  type Call,
  type Endpoint,
  type Message,
  type Provider,
  type Response,
} from "../turn.ts"

const budgets: Record<string, number> = { minimal: 1024, low: 4096, medium: 16384, high: 32768 }

export function anthropic(endpoint: Endpoint): Provider {
  return {
    async complete(req) {
      let system = req.instructions
      if (req.schema && !req.strictSchema) system += `\n\nThe required schema:\n${JSON.stringify(req.schema)}`
      const budget = req.effort && Object.hasOwn(budgets, req.effort) ? budgets[req.effort] : undefined
      const body: Record<string, unknown> = {
        model: req.model,
        max_tokens: budget ? Math.max(req.maxOutput ?? 32000, budget + 4096) : (req.maxOutput ?? 32000),
        stream: true,
        messages: encode(req.messages),
      }
      if (req.schema && req.strictSchema)
        body.output_config = { format: { type: "json_schema", schema: req.schema } }
      if (system) body.system = [{ type: "text", text: system, cache_control: { type: "ephemeral" } }]
      if (budget) body.thinking = { type: "enabled", budget_tokens: budget }
      if (req.tools.length)
        body.tools = req.tools.map((t) => ({
          name: t.name,
          description: t.description,
          input_schema: t.parameters,
        }))
      const choice = req.toolChoice
      if (choice && req.tools.length) {
        if (budget && (choice === "required" || typeof choice === "object"))
          throw new TypeError("Messages cannot force tool use with extended thinking")
        body.tool_choice =
          typeof choice === "object"
            ? { type: "tool", name: choice.name, disable_parallel_tool_use: true }
            : { type: choice === "required" ? "any" : choice }
      }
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
    else if (m.native?.protocol === "anthropic") add("assistant", structuredClone(m.native.items))
    else
      add("assistant", [
        ...(m.text ? [{ type: "text", text: m.text }] : []),
        ...m.calls.map((c) => ({ type: "tool_use", id: c.id, name: c.name, input: parse(c.arguments) })),
      ])
  }
  const last = turns.at(-1)?.content.at(-1)
  if (last) last.cache_control = { type: "ephemeral" }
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

async function decode(events: Stream, onText?: (delta: string) => void): Promise<Response> {
  const blocks: any[] = []
  const json: string[] = []
  const open = new Set<number>()
  let model: string | undefined
  const usage: Record<string, number> = {}
  let stop = ""
  for await (const { data } of events) {
    if (
      (data.index !== undefined ||
        (typeof data.type === "string" && data.type.startsWith("content_block_"))) &&
      (!Number.isSafeInteger(data.index) || data.index < 0 || data.index > 4095)
    )
      throw new ProviderError("invalid block index", 200)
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
        throw new ProviderError(
          data.error?.message || "the provider reported an error",
          200,
          String(data.error?.type ?? ""),
        )
      case "message_stop": {
        if (open.size) invalid("unfinished content block")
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
