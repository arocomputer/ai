import assert from "node:assert/strict"
import { test } from "node:test"
import { budget } from "../ts/models/index.ts"

test("both headroom values share the remaining context and respect separate caps", () => {
  const limits = { context: 8192, input: 6400, output: 2048 }
  assert.deepEqual(budget(limits, { input: 6000, output: 1024, reserve: 512 }), {
    input: 400,
    output: 656,
    fits: true,
    exceeded: [],
  })
  assert.deepEqual(budget(limits, { input: 7000, output: 2200 }), {
    input: 0,
    output: 0,
    fits: false,
    exceeded: ["context", "input", "output"],
  })
})

test("an absent context, an unknown count and an exhausted window are distinct", () => {
  assert.deepEqual(budget({ output: 500 }, { input: 100 }), {
    input: undefined,
    output: 500,
    fits: undefined,
    exceeded: [],
  })
  assert.deepEqual(budget({ context: 1000, output: 500 }, {}), {
    input: undefined,
    output: undefined,
    fits: undefined,
    exceeded: [],
  })
  assert.deepEqual(budget({ context: 0 }, { input: 0 }), {
    input: 0,
    output: 0,
    fits: true,
    exceeded: [],
  })
  assert.equal(budget(undefined, { input: 1 }).fits, undefined)
  assert.equal(budget({ output: 0 }, { output: 1 }).fits, false)
})

test("invalid counts fail and combined overflow never appears to fit", () => {
  for (const value of [-1, 0.5, Infinity, NaN, Number.MAX_SAFE_INTEGER + 1]) {
    assert.throws(() => budget({ context: value }, { input: 1 }), RangeError)
    assert.throws(() => budget({ context: 100 }, { input: value }), RangeError)
  }
  const max = Number.MAX_SAFE_INTEGER
  assert.deepEqual(budget({ context: max }, { input: max, reserve: 1 }), {
    input: 0,
    output: 0,
    fits: false,
    exceeded: ["context"],
  })
})
