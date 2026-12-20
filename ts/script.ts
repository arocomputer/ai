// A scripted model for tests. It stands in for fetch, so Ai's own encoding and validation still run.
import type { Usage } from "./turn.ts"

/** One reply. A string is a complete text reply. */
export type Step =
  | string
  | {
      text?: string
      /** Arguments default to `{}`, and IDs to `call_1`, `call_2` and so on. */
      calls?: readonly { name: string; arguments?: object | string; id?: string }[]
      /** Left out, the reply reports no usage. */
      usage?: Pick<Usage, "input" | "output"> & { cached?: number }
      /** End the reply early. */
      outcome?: "refused" | "truncated"
      /** Fail with this HTTP status instead. A client with retries tries again at once. */
      status?: number
    }

/** Pass it to `connect` as `fetch`. `requests` holds what was sent, without credentials. */
export type Script = ((url: string, init: RequestInit) => Promise<Response>) & {
  readonly requests: { url: string; body: any }[]
}

type Call = { id: string; name: string; arguments: string }
type Parts = { text: string; calls: Call[]; usage?: Exclude<Step, string>["usage"]; outcome?: "refused" | "truncated" }

/**
 * Answer each request with the next step, in the protocol the client speaks. A request beyond the
 * last step fails with the code `script_ended`.
 */
export function script(...steps: Step[]): Script {
  const requests: Script["requests"] = []
  let ids = 0
  async function reply(url: string, init: RequestInit) {
    const next = steps[requests.length]
    requests.push({ url, body: JSON.parse(String(init.body)) })
    if (next === undefined) return fail(400, "script_ended")
    const step = typeof next === "string" ? { text: next } : next
    if (step.status) return fail(step.status, "scripted")
    const calls = (step.calls ?? []).map(({ id, name, arguments: args = {} }) => ({
      id: id ?? "call_" + ++ids,
      name,
      arguments: typeof args === "string" ? args : JSON.stringify(args),
    }))
    const parts = { text: step.text ?? "", calls, usage: step.usage, outcome: step.outcome }
    const path = new URL(url).pathname
    const events = path.endsWith("/responses")
      ? responses(parts)
      : path.endsWith("/messages")
        ? messages(parts)
        : chat(parts)
    const body = events.map((event) => "data: " + JSON.stringify(event) + "\n\n").join("")
    return new Response(body, { headers: { "content-type": "text/event-stream" } })
  }
  return Object.assign(reply, { requests })
}

function fail(status: number, code: string) {
  const error = { type: code, code, message: "The test script returned this failure" }
  return Response.json({ error }, { status, headers: { "retry-after": "0" } })
}

function chat({ text, calls, usage, outcome }: Parts): object[] {
  const tool_calls = calls.map(({ id, ...call }, index) => ({ index, id, type: "function", function: call }))
  return [
    { choices: [{ delta: { ...(text ? { content: text } : {}), ...(calls.length ? { tool_calls } : {}) } }] },
    {
      choices: [
        {
          delta: outcome === "refused" ? { refusal: "Refused" } : {},
          finish_reason: outcome === "truncated" ? "length" : calls.length ? "tool_calls" : "stop",
        },
      ],
      usage: usage && {
        prompt_tokens: usage.input,
        completion_tokens: usage.output,
        prompt_tokens_details: { cached_tokens: usage.cached ?? 0 },
      },
    },
  ]
}

function responses({ text, calls, usage, outcome }: Parts): object[] {
  const content = [
    ...(text ? [{ type: "output_text", text }] : []),
    ...(outcome === "refused" ? [{ type: "refusal", refusal: "Refused" }] : []),
  ]
  const cut = outcome === "truncated"
  return [
    ...(text ? [{ type: "response.output_text.delta", delta: text }] : []),
    {
      type: cut ? "response.incomplete" : "response.completed",
      response: {
        status: cut ? "incomplete" : "completed",
        incomplete_details: cut ? { reason: "max_output_tokens" } : null,
        output: [
          ...(content.length ? [{ type: "message", role: "assistant", content }] : []),
          ...calls.map(({ id, ...call }) => ({ type: "function_call", call_id: id, ...call })),
        ],
        usage: usage && {
          input_tokens: usage.input,
          output_tokens: usage.output,
          input_tokens_details: { cached_tokens: usage.cached ?? 0 },
        },
      },
    },
  ]
}

function messages({ text, calls, usage, outcome }: Parts): object[] {
  const blocks = [
    ...(text ? [[{ type: "text", text: "" }, { type: "text_delta", text }]] : []),
    ...calls.map(({ id, name, arguments: json }) => [
      { type: "tool_use", id, name, input: {} },
      { type: "input_json_delta", partial_json: json },
    ]),
  ]
  const stop = { refused: "refusal", truncated: "max_tokens", done: calls.length ? "tool_use" : "end_turn" }
  const cached = usage?.cached ?? 0
  return [
    ...blocks.flatMap(([content_block, delta], index) => [
      { type: "content_block_start", index, content_block },
      { type: "content_block_delta", index, delta },
      { type: "content_block_stop", index },
    ]),
    {
      type: "message_delta",
      delta: { stop_reason: stop[outcome ?? "done"] },
      // Anthropic counts cached tokens apart from the rest of the input.
      usage: usage && {
        input_tokens: usage.input - cached,
        output_tokens: usage.output,
        cache_read_input_tokens: cached,
      },
    },
    { type: "message_stop" },
  ]
}