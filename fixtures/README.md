# One turn in three protocols

These synthetic inputs are shared test data for any implementation. No account,
model access or particular programming language is required.

1. Read `request` in [contract.json](contract.json). Use the model and protocol
   for the client and a fake HTTP endpoint rooted at `https://example.invalid/v1`.
2. For each row of [turns.json](turns.json), check the request path and the
   field named by `limit` against the requested output token budget.
3. Send each event as UTF-8 JSON prefixed with `data: ` and followed by two CRLF
   sequences. Split the stream across byte boundaries, including inside the emoji.
4. Compare concatenated deltas, final text, ordered calls and token counts with
   `expected`. Compare arguments as strings. Cached input is part of total input.
   Provider-specific replay data is deliberately outside this comparison.
5. Repeat without the final event. The turn must fail even though the tool call
   looks complete. No call may be executed.

The [TypeScript runner](../ts/test/contract.test.ts), [native Go client](../go/README.md)
and [native Rust client](../rust/README.md) read these files directly. Add a
portable fixture for each newly supported behavior, and keep every client
passing it. When the clients disagree,
TypeScript is the reference.

## Failure and replay cases

For [boundaries.json](boundaries.json), stream either the exact UTF-8 `chunks`
without extra delimiters, or serialize `events` as above. Compare `expected`
against the returned outcome. An `error` rejects the turn. For `cancelled`,
cancel synchronously on the first text delta and expect cancellation. Only
`tools` may expose calls. Compare usage when specified. A null means the reply must not report any.

[The fragmentation test](../ts/test/fragmentation.test.ts) uses 1,200 reproducible
seeds per protocol to vary line endings, chunk boundaries and the location
of truncated or invalid UTF-8 data. A valid stream must keep the same text, tool arguments and usage.
A cut stream must reject the turn. Add a portable case here when a seed
reveals a new failure.

For [replay.json](replay.json), prepend `prefix` to the matching successful
turn. For Messages, increment all original content block indices and insert
the prefix immediately after message_start. Append the returned assistant
message and a tool result for call `a`, name `lookup`, output `ok`. On the
next request, compare the array in `field` after the initial user message
with `suffix`. Keep opaque signed and encrypted data intact.

## Requests

Each row of [requests.json](requests.json) has a `connect` ID, its `options` and a `turn`.
Connect with a fake transport and send the turn. Reply with any stream. The
reply is not compared.

- Compare the request `url`, the complete `headers` map with lowercase names,
  and `body` as parsed JSON. Key order doesn't matter. Send nothing else.
- A `rejected` row must fail before any request or key lookup.

## Errors

Each row of [errors.json](errors.json) is one failed turn on a custom
connection with key `k`. Reply with `status`, `headers` and `body`, or with
HTTP 200 and the `chunks` joined, or the bytes in `hex`.

- Compare the error's `status`, `code`, `message`, `detail` and `wait`
  in milliseconds with `expected`. A missing `detail` or `wait` means the error
  carries none. `message` repeats only the provider's error code.
- `overflowed` is the answer to "did the conversation exceed the context window?"
- For `retried`, allow one retry and cancel inside the retry notification.
  A transient failure reaches the notification. A permanent one never does.

## Structured answers

For each row of [answers.json](answers.json), return `text` as the whole reply
of a structured turn. The turn succeeds only when `accepted` is true. A
rejected row must fail before the application's parser runs.

## Scripted models

Each row of [script.json](script.json) is one `step` for the test helper, in
`@arocomputer/ai/test` and `aro.computer/ai/test`. Script it, send any turn in
each of the three protocols and compare the reply with `expected`. A null `usage`
means the reply must not report any. A row with `status` fails with that status
and `code`.

## Catalog, cost and discovery

[catalog.json](catalog.json) holds a small models.dev snapshot in `catalog`
and the expected answers. Compare results as JSON, where an unknown value is
an absent field.

- `find`: resolve `name` to `model`, or fail when `rejected`.
- `list`: the `provider/model` names matching `filter`, in catalog order.
- `unsupported`: the `reasons` the named model fails `needs`, in order.
- `cost`: the breakdown for `usage`, or `null` when there is no estimate.
- `budget`: the headroom for `need` under `limits`, or fail when `rejected`.
- `invalid`: each `catalog` must be rejected.
- `discover`: serve `body` as the model list of `https://example.invalid/v1/`
  and compare `discovery`. A `rejected` row fails with code `invalid_model_list`.
