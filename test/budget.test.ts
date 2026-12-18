import assert from "node:assert/strict"
import { test } from "node:test"
import { tokenBudget } from "../src/index.ts"

test("both headroom values share the remaining context and respect separate caps", () => {
  const limits = { context: 8192, input: 6400, output: 2048 }
  assert.deepEqual(tokenBudget(limits, { input: 6000, output: 1024, reserve: 512 }), {
    input: 400,
    output: 656,
    fits: true,
    exceeded: [],
  })
  assert.deepEqual(tokenBudget(limits, { input: 7000, output: 2200 }), {
    input: 0,
    output: 0,
    fits: false,
    exceeded: ["context", "input", "output"],
  })
})

test("an absent context, an unknown count and an exhausted window are distinct", () => {
  assert.deepEqual(tokenBudget({ output: 500 }, { input: 100 }), {
    input: undefined,
    output: 500,
    fits: undefined,
    exceeded: [],
  })
  assert.deepEqual(tokenBudget({ context: 1000, output: 500 }, {}), {
    input: undefined,
    output: undefined,
    fits: undefined,
    exceeded: [],
  })
  assert.deepEqual(tokenBudget({ context: 0 }, { input: 0 }), {
    input: 0,
    output: 0,
    fits: true,
    exceeded: [],
  })
  assert.equal(tokenBudget(undefined, { input: 1 }).fits, undefined)
  assert.equal(tokenBudget({ output: 0 }, { output: 1 }).fits, false)
})

test("invalid counts fail and combined overflow never appears to fit", () => {
  for (const value of [-1, 0.5, Infinity, NaN, Number.MAX_SAFE_INTEGER + 1]) {
    assert.throws(() => tokenBudget({ context: value }, { input: 1 }), RangeError)
    assert.throws(() => tokenBudget({ context: 100 }, { input: value }), RangeError)
  }
  const max = Number.MAX_SAFE_INTEGER
  assert.deepEqual(tokenBudget({ context: max }, { input: max, reserve: 1 }), {
    input: 0,
    output: 0,
    fits: false,
    exceeded: ["context"],
  })
})
