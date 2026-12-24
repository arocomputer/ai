# Check models and costs

Use [models.dev](https://models.dev) to check whether a model supports
tool calls. After a request, [estimate its cost](#estimate-a-turn) from
the token counts. Your app decides when to download and cache the catalog.

## Discover served models

To list models on a trusted OpenAI-compatible server, use the same API
root you would pass to [connect](providers.md#custom-endpoints). With a
[local llama.cpp server](providers.md#local-servers) running, save this
as `discover.mts`, `main.go` or `src/main.rs` and run `node discover.mts`, `bun discover.mts`, `go run .` or `cargo run`.

```ts
import * as models from "@arocomputer/ai/models"

const server = await models.discover({ baseURL: "http://127.0.0.1:8080/v1", key: "" })
for (const model of server.models) {
  console.log(model.id, model.context ?? "context unknown")
}
```

```go
package main

import (
	"context"
	"fmt"
	"log"

	"aro.computer/ai"
	"aro.computer/ai/models"
)

func main() {
	server, err := models.Discover(context.Background(), ai.Endpoint{BaseURL: "http://127.0.0.1:8080/v1"})
	if err != nil {
		log.Fatal(err)
	}
	for _, model := range server.Models {
		if model.Context == nil {
			fmt.Println(model.ID, "context unknown")
			continue
		}
		fmt.Println(model.ID, *model.Context)
	}
}
```

```rs
use ai::Endpoint;
use ai::models::discover;

#[tokio::main]
async fn main() -> Result<(), ai::Error> {
    let endpoint = Endpoint {
        base_url: "http://127.0.0.1:8080/v1".into(),
        ..Default::default()
    };
    let server = discover(endpoint).await?;
    for model in server.models {
        match model.limits.context {
            Some(context) => println!("{} {context}", model.id),
            None => println!("{} context unknown", model.id),
        }
    }
    Ok(())
}
```

This opt-in call sends a GET to `/models` under the selected root.
Use `key` for the server's bearer credential. Ai rejects redirects.
An async key supplier can renew once after a 401. Set `signal` for
cancellation or a shorter deadline. The default response limit is 4 MiB.

The list describes what the server advertises. Ai reads token limits from
`limit` when present. If llama.cpp omits the context limit, Ai uses the
active window in `meta.n_ctx` when available. The training window can be
much larger than the window available to the application. Keep the API
root and credentials under application control. Ai preserves extra fields
under `reported` as untrusted data and leaves absent limits unknown.
It never contacts models.dev or tests a model during discovery. To check
behavior, [run a probe](evaluate.md).

## Plan a token budget

Count the whole request with the provider's tokenizer, including tool
schemas, instructions and message framing. Pass those counts and the
limits from a catalog model, a discovered model or your deployment.

```ts
import * as models from "@arocomputer/ai/models"

const limits = { context: 8192, output: 2048 }
const request = { input: 6000, output: 1024, reserve: 512 }
const room = models.budget(limits, request)
console.log(room.fits, room.input, room.output)
```

```go
package main

import (
	"fmt"
	"log"

	"aro.computer/ai/models"
)

func main() {
	limits := models.TokenLimits{Context: new(int64(8192)), Output: new(int64(2048))}
	room, err := limits.Budget(models.TokenNeed{Input: new(int64(6000)), Output: 1024, Reserve: 512})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(*room.Fits, *room.Input, *room.Output)
}
```

```rs
use ai::models::{TokenLimits, TokenNeed};

fn main() -> Result<(), ai::Error> {
    let limits = TokenLimits {
        context: Some(8192),
        output: Some(2048),
        ..Default::default()
    };
    let room = limits.budget(&TokenNeed {
        input: Some(6000),
        output: 1024,
        reserve: 512,
    })?;
    println!("{:?} {:?} {:?}", room.fits, room.input, room.output);
    Ok(())
}
```

This prints `true 656 656`, each inside `Some(…)` in Rust. Input and output share the remaining 656 tokens.
`reserve` keeps space available for later work. Ai never trims messages
or changes a turn's output limit for you.

If the request exceeds any known limits, `fits` is false and `exceeded`
lists those limits. Otherwise, `fits` is unknown, so absent in TypeScript, `nil`
in Go and `None` in Rust, if the context window
or input count is unknown. A true result covers only the limits you
supplied. A server can still reject the request.

## Check a model

Save this as `model.mts`, `main.go` or `src/main.rs` in [your project](install.md) and set `MODEL` to
an OpenAI model ID. The example downloads the public catalog without
sending a prompt. It checks for tool support, an 8,192-token context
window and an output limit of at least 1,024 tokens.

```ts
import * as models from "@arocomputer/ai/models"

const catalog = await models.load({ signal: AbortSignal.timeout(10_000) })
const model = models.find(catalog, "openai/" + process.env.MODEL)
const reasons = models.unsupported(model, {
  tools: true,
  context: 8192,
  output: 1024,
})
console.log(model.id, reasons)
```

```go
package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"time"

	"aro.computer/ai/models"
)

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	catalog, err := models.Load(ctx, nil)
	if err != nil {
		log.Fatal(err)
	}
	model, err := catalog.Find("openai/" + os.Getenv("MODEL"))
	if err != nil {
		log.Fatal(err)
	}
	reasons, err := model.Unsupported(models.Requirements{Tools: true, Context: 8192, Output: 1024})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(model.ID, reasons)
}
```

```rs
use std::time::Duration;

use ai::models::{Requirements, load};

#[tokio::main]
async fn main() -> Result<(), Box<dyn std::error::Error>> {
    let catalog = tokio::time::timeout(Duration::from_secs(10), load(None)).await??;
    let model = catalog.find(&format!("openai/{}", std::env::var("MODEL")?))?;
    let needs = Requirements {
        tools: true,
        context: 8192,
        output: 1024,
        ..Default::default()
    };
    println!("{} {:?}", model.id, model.unsupported(&needs)?);
    Ok(())
}
```

Run `bun model.mts`, `node model.mts`, `go run .` or `cargo run`. You'll see the model ID and a
list of unmet or unknown requirements. An empty list means the
catalog reports support for every requested feature. A reason like
`tools unknown` means the catalog lacks evidence.

To check for [native structured answers](structured.md), add `structured: true`
to the criteria.
`find` takes a `provider/model` name and preserves further slashes in the
model ID. It fails for missing entries and unsupported routes.

For a repeatable check, use a reviewed snapshot like the
[offline catalog example](../consumers/ts/catalog.ts). Treat endpoint URLs
and environment variable names as untrusted metadata. Choose trusted
destinations and keys in your app. The provider determines account access.

## Find matching models

To compare providers without a model request, run
[models.ts](../ts/examples/models.ts) from the [source checkout](install.md#work-from-a-checkout).
For example, `bun ts/examples/models.ts google` estimates the cost of 1,000
tool-enabled turns and lists the lowest priced matches.

Load the public catalog, or pass a saved document to `parse`. The download has a 32 MiB limit and
a 30-second default timeout. Supply your own `signal` to change the deadline.
In Rust, `load(None)` uses the default HTTP client.

```ts
import * as models from "@arocomputer/ai/models"

const catalog = await models.load()
const choices = models.list(catalog, {
  provider: "google",
  tools: true,
  input: 6000,
  output: 1024,
})
console.log(choices.map(model => model.id))
```

```go
package main

import (
	"context"
	"fmt"
	"log"

	"aro.computer/ai/models"
)

func main() {
	catalog, err := models.Load(context.Background(), nil)
	if err != nil {
		log.Fatal(err)
	}
	choices, err := catalog.List(models.Filter{
		Provider:     "google",
		Requirements: models.Requirements{Tools: true, Input: 6000, Output: 1024},
	})
	if err != nil {
		log.Fatal(err)
	}
	for _, model := range choices {
		fmt.Println(model.ID)
	}
}
```

```rs
use ai::models::{Filter, Requirements, load};

#[tokio::main]
async fn main() -> Result<(), ai::Error> {
    let catalog = load(None).await?;
    let filter = Filter {
        provider: "google".into(),
        needs: Requirements {
            tools: true,
            input: 6000,
            output: 1024,
            ..Default::default()
        },
        ..Default::default()
    };
    for model in catalog.list(&filter)? {
        println!("{}", model.id);
    }
    Ok(())
}
```

`input` is your estimate, including conversation history and tools. Ai checks
any separate input limit, the output limit and room for both in the context
window. Even an output-only requirement must fit the context window.
Set `context` for a larger minimum window. You can also filter by
`protocol`, `structured` and `reasoning`. Results exclude unsupported routes
and models known to lack text output. Models requiring a resource-specific
URL may be absent. Availability and billing depend on your provider.
Selecting a model never sends a request.

## Estimate a turn

Pass `cost` the completed reply and the catalog entry for the
model that served the request. In Go and Rust, it's a method on the model.

```ts
import { type Reply } from "@arocomputer/ai"
import * as models from "@arocomputer/ai/models"

export function price(model: models.Model, reply: Reply) {
  const usd = models.cost(model, reply)?.total
  return usd === undefined ? "Price unknown" : "$" + usd.toFixed(6)
}
```

```go
package preview

import (
	"fmt"

	"aro.computer/ai"
	"aro.computer/ai/models"
)

func Price(model models.Model, reply ai.Reply) string {
	cost, known := model.Cost(reply)
	if !known {
		return "Price unknown"
	}
	return fmt.Sprintf("$%.6f", cost.Total)
}
```

```rs
use ai::Reply;
use ai::models::Model;

pub fn price(model: &Model, reply: &Reply) -> String {
    match model.cost(reply) {
        Some(cost) => format!("${:.6}", cost.total),
        None => "Price unknown".into(),
    }
}
```

The estimate uses USD rates per million text tokens. For example,
1,000 uncached input tokens at $2 per million and 100 output tokens at
$10 per million add up to $0.003. Cache reads and writes are already part
of total input. Ai applies their separate rates where needed.

The result has
`input`, `output`, `cached`, `cacheWrite` and `total` in USD. For context
tiers, Ai uses the highest threshold strictly exceeded by total input
tokens, including cached tokens. The legacy 200k threshold applies only
when the catalog supplies no tiers.

A known free turn returns zero. Missing usage, missing applicable rates,
unsupported tiers and distinct reasoning prices return `undefined`, `false` as
Go's second value or `None` in Rust.
Keep unknown prices visible. These estimates describe text tokens at
catalog prices. Check your provider for plan credits, discounts and fees.
