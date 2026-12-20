// Stateless Responses turns replay encrypted reasoning from the caller’s transcript.
import { failure, interrupted, send, type Stream } from "../transport/sse.ts"
import { result, invalid } from "./result.ts"
import { describe } from "../schema.ts"
import {
  type Call,
  type Endpoint,
  type Message,
  type Provider,
  type Reply,
} from "../turn.ts"

/** Adjusts the request for a server. */
export type ResponsesOptions = {
  /** Ask for encrypted reasoning, which stateless turns replay. */
  reasoning?: boolean
  /** Groups the tools under this name, which ChatGPT plans require. */
  namespace?: string
  /** Offer only the named tool and require a call, for servers that reject the standard selector. */
  isolateNamedTool?: boolean
}

export function responses(
  endpoint: Endpoint,
  { reasoning, namespace, isolateNamedTool }: ResponsesOptions = {},
): Provider {
  return {
    async generate(req) {
      const body: Record<string, unknown> = {
        model: req.model,
        input: req.messages.flatMap(encode),
        stream: true,
        store: false,
      }
      if (req.maxTokens !== undefined) body.max_output_tokens = req.maxTokens
      if (req.instructions) body.instructions = req.instructions
      if (reasoning) body.include = ["reasoning.encrypted_content"]
      if (req.effort) body.reasoning = { effort: req.effort }
      if (req.tools.length) {
        const choice = req.choice
        let tools = req.tools
        if (choice && typeof choice === "object") {
          body.parallel_tool_calls = false
          // llama.cpp parses named choices as Chat Completions objects even on /responses.
          if (namespace || isolateNamedTool) {
            tools = tools.filter((t) => t.name === choice.name)
            body.tool_choice = "required"
          } else body.tool_choice = { type: "function", name: choice.name }
        } else if (choice) body.tool_choice = choice
        const functions = tools.map((t) => ({
          type: "function",
          name: t.name,
          description: t.description,
          parameters: describe(t.schema),
        }))
        body.tools = namespace
          ? [{ type: "namespace", name: namespace, description: "Application tools.", tools: functions }]
          : functions
      }
      if (req.schema)
        body.text = {
          format: {
            type: "json_schema",
            name: "answer",
            schema: describe(req.schema, req.strict),
            ...(req.strict ? { strict: true } : {}),
          },
        }
      return send(
        endpoint,
        "/responses",
        (key) => ({ authorization: `Bearer ${key}` }),
        req,
        body,
        (events, onText) => decode(events, onText, namespace),
      )
    },
  }
}

function encode(m: Message): unknown[] {
  switch (m.role) {
    case "user":
      return [{ type: "message", role: "user", content: [{ type: "input_text", text: m.text }] }]
    case "tool":
      return [{ type: "function_call_output", call_id: m.id, output: m.output }]
    case "assistant":
      if (m.native?.protocol === "responses") return m.native.items
      return [
        ...(m.text
          ? [{ type: "message", role: "assistant", content: [{ type: "output_text", text: m.text }] }]
          : []),
        ...m.calls.map((c) => ({
          type: "function_call",
          call_id: c.id,
          name: c.name,
          arguments: c.arguments,
        })),
      ]
  }
}

function checkStatus(item: { type: string; status?: string }, partial: boolean) {
  if (item.status == null || item.status === "completed") return
  if (item.status === "incomplete") {
    if (!partial) invalid("incomplete response item")
  } else if (item.type === "message" || item.type === "function_call") invalid("unexpected item status")
}

async function decode(
  events: Stream,
  onText?: (delta: string) => void,
  namespace?: string,
): Promise<Reply> {
  const streamed: any[] = []
  const pending = new Map<number, { item: Record<string, unknown>; args?: string; done?: boolean }>()
  const finished = new Set<number>()
  let refusal = false
  let shown = false
  for await (const { event, data } of events) {
    switch (data.type ?? event) {
      case "response.output_text.delta":
        if (typeof data.delta !== "string") invalid("invalid response text delta")
        shown ||= data.delta !== ""
        onText?.(data.delta)
        break
      case "response.refusal.delta":
      case "response.refusal.done":
        refusal = true
        break
      case "response.output_item.added": {
        if (data.item?.type !== "function_call") break
        const index = data.output_index
        if (!Number.isSafeInteger(index) || index < 0 || pending.has(index) || finished.has(index))
          invalid("invalid tool announcement")
        const args = data.item.arguments
        if (args !== undefined && typeof args !== "string") invalid("invalid initial tool arguments")
        pending.set(index, { item: data.item, args: args || undefined })
        break
      }
      case "response.function_call_arguments.delta":
      case "response.function_call_arguments.done": {
        const call = pending.get(data.output_index)
        if (!call || call.done || (call.item.id && data.item_id && call.item.id !== data.item_id))
          invalid("unexpected tool arguments")
        if ((data.type ?? event) === "response.function_call_arguments.delta") {
          if (typeof data.delta !== "string") invalid("invalid tool delta")
          call.args = (call.args ?? "") + data.delta
        } else {
          if (typeof data.arguments !== "string" || (call.args !== undefined && data.arguments !== call.args))
            invalid("conflicting tool arguments")
          call.args = data.arguments
          call.done = true
        }
        break
      }
      case "response.output_item.done": {
        const index = data.output_index
        if (index !== undefined) {
          if (!Number.isSafeInteger(index) || index < 0 || finished.has(index))
            invalid("invalid output index")
          finished.add(index)
        }
        const call = pending.get(index)
        if (call) {
          if (
            data.item?.type !== "function_call" ||
            ["id", "call_id", "name", "namespace"].some((key) => call.item[key] !== data.item[key]) ||
            (call.args !== undefined && call.args !== data.item.arguments)
          )
            invalid("conflicting announced tool call")
          pending.delete(index)
        }
        if (typeof data.item?.type !== "string") invalid("invalid response item")
        if (
          data.item.type === "message" &&
          Array.isArray(data.item.content) &&
          data.item.content.some((p: any) => p?.type === "refusal")
        )
          refusal = true
        streamed.push(data.item)
        break
      }
      case "response.completed":
      case "response.incomplete": {
        const r = data.response
        if (
          !r ||
          typeof r !== "object" ||
          Array.isArray(r) ||
          (r.status !== undefined && !["completed", "incomplete"].includes(r.status))
        )
          invalid("unexpected response status")
        if (r.output !== undefined && !Array.isArray(r.output)) invalid("invalid response output")
        const partial = (data.type ?? event) === "response.incomplete" || r.status === "incomplete"
        if (!partial && pending.size) invalid("unfinished tool call")
        if (r.error != null || (!partial && r.incomplete_details?.reason != null))
          invalid("conflicting response status")
        const items: any[] = []
        const calls: Call[] = []
        let text = ""
        for (const item of r.output ?? streamed) {
          if (typeof item?.type !== "string") invalid("invalid response item")
          checkStatus(item, partial)
          if (item.type === "reasoning" && !item.encrypted_content) continue
          items.push(item)
          if (item.type === "function_call") {
            let name = item.name
            if (typeof name !== "string") invalid("invalid tool name")
            if (item.namespace && item.namespace !== namespace) invalid("unexpected tool namespace")
            if (namespace && [".", ":", "/"].some((sep) => name.startsWith(namespace + sep)))
              name = name.slice(namespace.length + 1)
            calls.push({ id: item.call_id, name, arguments: item.arguments })
          }
          if (item.type === "message") {
            // The item is replayed as it came, so another role would speak for the user or the app.
            if (item.role != null && item.role !== "assistant") invalid("unexpected message role")
            if (!Array.isArray(item.content)) invalid("invalid message")
            for (const part of item.content) {
              if (part?.type === "refusal") refusal = true
              if (part?.type === "output_text") {
                if (typeof part.text !== "string") invalid("invalid output text")
                text += part.text
              }
            }
          }
        }
        if (r.output && streamed.length) {
          for (const item of streamed) checkStatus(item, partial)
          const proposed = streamed.filter((i) => i?.type === "function_call")
          const final = items.filter((i) => i.type === "function_call")
          if (
            proposed.length !== final.length ||
            proposed.some((item, i) =>
              ["call_id", "name", "namespace", "arguments"].some((k) => item[k] !== final[i][k]),
            )
          )
            invalid("conflicting tool calls in final response")
        }
        if (shown && !text && !partial) invalid("completed response lost its streamed text")
        const u = r.usage ?? {}
        const incomplete = refusal
          ? "refusal"
          : partial
            ? r.incomplete_details?.reason || "incomplete"
            : undefined
        return result({
          text,
          calls,
          model: r.model,
          stop: r.incomplete_details?.reason ?? r.status ?? (partial ? "incomplete" : "completed"),
          incomplete,
          native: { protocol: "responses", items },
          input: u.input_tokens,
          output: u.output_tokens,
          cached: u.input_tokens_details?.cached_tokens,
        })
      }
      case "response.failed":
        throw failure(
          "the response failed",
          200,
          data.response?.error?.code,
          data.response?.error?.message,
        )
      case "error":
        throw failure(
          "the provider reported an error",
          200,
          data.code ?? data.error?.code,
          data.message || data.error?.message,
        )
    }
  }
  interrupted()
}
