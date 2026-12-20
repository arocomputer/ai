import { answer, decode, tool, user, type Message } from "@arocomputer/ai"
import { z } from "zod"
import { ai } from "./local.ts"

const customer = "c1"
const orders = new Map([
  ["A102", { customer: "c1", delivery: true, status: "Shipped on Monday. Tracking email sent." }],
  ["A103", { customer: "c1", delivery: false, status: "Awaiting collection at the North Street store." }],
  ["B404", { customer: "c2", delivery: true, status: "Processing" }],
])
const ID = z.string().regex(/^[A-Z][0-9]{3}$/, "Expected an ID like A102")
const lookup = tool({
  name: "lookup_order",
  description: "Get the status of an order by its exact order ID.",
  schema: z.object({ id: ID }),
})

const id = ID.parse(process.argv[2] ?? "A102")
const messages: Message[] = [user("What is the status of order " + id + "?")]
const first = await ai.generate({
  messages,
  tools: [lookup],
  choice: { name: lookup.name },
  maxTokens: 128,
  instructions: "Call lookup_order for this order. Never guess a status.",
})
if (first.outcome !== "tools" || first.calls.length !== 1)
  throw new Error("Expected one order lookup")
const [call] = decode(first.calls, [lookup])
const order = orders.get(call.args.id)
if (call.args.id !== id || order?.customer !== customer) throw new Error("Order unavailable")
const { status } = order
messages.push(first.message, answer(call, status))
console.log(id, status)
const { value } = await ai.parse({
  messages,
  instructions: "Choose a relevant follow-up question for the customer based on the order lookup result.",
  maxTokens: 80,
  schema: z.object({
    question: z.enum([
      order.delivery ? "Where can I track my delivery?" : "What should I bring to collect my order?",
      "How can I contact support?",
    ]),
  }),
})
console.log("Suggested follow-up:", value.question)