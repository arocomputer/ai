import { isObject } from "../transport/json.ts"
import type { Model } from "./catalog.ts"

/** Token limits shared by catalog models, discovered server entries and tokenBudget. */
export type TokenLimits = Pick<Model, "context" | "input" | "output">

/** Counts supplied by the caller. Ai never estimates tokens from characters or text. */
export type TokenNeed = {
  /** Prompt tokens counted by the caller. Omit when the count is unknown. */
  input?: number
  /** Reply tokens to request, matching Request.maxOutput. Defaults to zero. */
  output?: number
  /** Context tokens to keep free, for example for a follow-up turn. Defaults to zero. */
  reserve?: number
}

export type TokenBudget = {
  /** More prompt tokens that fit before the input or context limit. Undefined when no known limit bounds input. */
  input?: number
  /** More reply tokens that fit beyond the requested output. Undefined when no known limit bounds output. */
  output?: number
  /** True when the request fits every reported limit, false when one is exceeded, undefined when fit is unknown. */
  fits?: boolean
  /** Reported limits exceeded, in the order context, input, output. */
  exceeded: ("context" | "input" | "output")[]
}

function integer(name: string, value: unknown) {
  if (value === undefined) return undefined
  if (typeof value !== "number" || !Number.isSafeInteger(value) || value < 0)
    throw new RangeError("invalid " + name)
  return value
}

function minDefined(a: number | undefined, b: number | undefined) {
  return a === undefined ? b : b === undefined ? a : Math.min(a, b)
}

/**
 * Compute token headroom from caller-supplied counts and optional context, input and output limits.
 * A catalog Model or a discovered model can be passed as limits directly.
 * Missing limits or a missing input count leave the affected headroom undefined instead of guessing.
 */
export function tokenBudget(limits: TokenLimits | undefined, need: TokenNeed): TokenBudget {
  if (limits !== undefined && !isObject(limits)) throw new TypeError("token limits must be an object")
  if (!isObject(need)) throw new TypeError("token counts must be an object")
  const context = integer("context limit", limits?.context)
  const inputLimit = integer("input limit", limits?.input)
  const outputLimit = integer("output limit", limits?.output)
  const input = integer("input token count", need.input)
  const output = integer("output token count", need.output) ?? 0
  const reserve = integer("reserve token count", need.reserve) ?? 0

  const sum = (input ?? 0) + output + reserve
  const contextExceeded = context !== undefined && sum > context
  const exceeded: TokenBudget["exceeded"] = []
  if (contextExceeded) exceeded.push("context")
  if (inputLimit !== undefined && input !== undefined && input > inputLimit) exceeded.push("input")
  if (outputLimit !== undefined && output > outputLimit) exceeded.push("output")

  const contextRoom = context === undefined ? undefined : Math.max(0, context - sum)
  const inputRoom =
    inputLimit === undefined || input === undefined ? undefined : Math.max(0, inputLimit - input)
  const outputRoom = outputLimit === undefined ? undefined : Math.max(0, outputLimit - output)
  const inputHeadroom = input === undefined ? undefined : minDefined(inputRoom, contextRoom)
  let outputHeadroom = minDefined(outputRoom, contextRoom)
  if (context !== undefined && input === undefined && outputHeadroom !== 0) outputHeadroom = undefined
  const fits = exceeded.length ? false : context !== undefined && input !== undefined ? true : undefined
  return { input: inputHeadroom, output: outputHeadroom, fits, exceeded }
}
