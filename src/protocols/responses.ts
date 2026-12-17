// Stateless Responses turns replay encrypted reasoning from the caller’s transcript.
import { interrupted, send, type Stream } from "../transport/sse.ts"
import { result, invalid } from "./result.ts"
import {
  ProviderError,
  type Call,
  type Endpoint,
  type Message,
  type Provider,
  type Response,
} from "../turn.ts"

/** Supply a tool namespace for ChatGPT plan access. */
export function responses(endpoint: Endpoint, reasoning = false, namespace?: string): Provider {
  return {
    async complete(req) {
      const body: Record<string, unknown> = {
        model: req.model,
        input: req.messages.flatMap(encode),
        stream: true,
        store: false,
      }
      // Namespaced plan requests keep their provider-managed output budget.
      if (!namespace && req.maxOutput !== undefined) body.max_output_tokens = req.maxOutput
      if (req.instructions) body.instructions = req.instructions
      if (reasoning) body.include = ["reasoning.encrypted_content"]
      if (req.effort) body.reasoning = { effort: req.effort }
      if (req.tools.length) {
        const functions = req.tools.map((t) => ({
          type: "function",
          name: t.name,
          description: t.description,
          parameters: t.parameters,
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
            schema: req.schema,
            ...(req.strictSchema ? { strict: true } : {}),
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
): Promise<Response> {
  const streamed: any[] = []
  let refusal = false
  for await (const { event, data } of events) {
    switch (data.type ?? event) {
      case "response.output_text.delta":
        if (typeof data.delta !== "string") invalid("invalid response text delta")
        onText?.(data.delta)
        break
      case "response.refusal.delta":
      case "response.refusal.done":
        refusal = true
        break
      case "response.output_item.done":
        if (typeof data.item?.type !== "string") invalid("invalid response item")
        if (
          data.item.type === "message" &&
          Array.isArray(data.item.content) &&
          data.item.content.some((p: any) => p?.type === "refusal")
        )
          refusal = true
        streamed.push(data.item)
        break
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
        throw new ProviderError(
          data.response?.error?.message || "the response failed",
          200,
          String(data.response?.error?.code ?? ""),
        )
      case "error":
        throw new ProviderError(
          data.message || data.error?.message || "the provider reported an error",
          200,
          String(data.code ?? data.error?.code ?? ""),
        )
    }
  }
  interrupted()
}
