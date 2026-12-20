import { answer, decode, tool, user, type Message } from "@arocomputer/ai"
import { ai } from "./local.ts"

const customer = "c1"
const orders = new Map([
  ["A102", { customer: "c1", delivery: true, status: "Shipped on Monday. Tracking email sent." }],
  ["A103", { customer: "c1", delivery: false, status: "Awaiting collection at the North Street store." }],
  ["B404", { customer: "c2", delivery: true, status: "Processing" }],
])
const lookup = tool({
  name: "lookup_order",
  description: "Get the status of an order by its exact order ID.",
  schema: {
    type: "object",
    properties: { id: { type: "string" } },
    required: ["id"],
    additionalProperties: false,
  },
  parse(input) {
    if (
      !input ||
      typeof input !== "object" ||
      !("id" in input) ||
      Object.keys(input).length !== 1 ||
      typeof input.id !== "string" ||
      !/^[A-Z]\d{3}$/.test(input.id)
    )
      throw new Error("Expected an ID like A102")
    return input.id
  },
})

const id = process.argv[2] ?? "A102"
if (!/^[A-Z]\d{3}$/.test(id)) throw new Error("Expected an ID like A102")
const messages: Message[] = [user("What is the status of order " + id + "?")]
const first = await ai.generate({
  messages,
  tools: [lookup],
  choice: { name: lookup.name },
  max: 128,
  instructions: "Call lookup_order for this order. Never guess a status.",
})
if (first.outcome !== "tools" || first.calls.length !== 1)
  throw new Error("Expected one order lookup")
const [call] = decode(first.calls, [lookup])
const order = orders.get(call.args)
if (call.args !== id || order?.customer !== customer) throw new Error("Order unavailable")
const { status } = order
messages.push(first.message, answer(call, status))
console.log(id, status)
const questions = [
  order.delivery ? "Where can I track my delivery?" : "What should I bring to collect my order?",
  "How can I contact support?",
]
const { value } = await ai.parse({
  messages,
  instructions: "Choose a relevant follow-up question for the customer based on the order lookup result.",
  max: 80,
  schema: {
    type: "object",
    additionalProperties: false,
    required: ["question"],
    properties: { question: { type: "string", enum: questions } },
  },
  parse(input) {
    if (
      !input ||
      typeof input !== "object" ||
      Object.keys(input).length !== 1 ||
      !("question" in input) ||
      typeof input.question !== "string" ||
      !questions.includes(input.question)
    )
      throw new Error("Unexpected follow-up question")
    return input.question
  },
})
console.log("Suggested follow-up:", value)
