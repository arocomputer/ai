import { anthropic } from "./protocols/anthropic.ts";
import { chat } from "./protocols/chat.ts";
import { responses } from "./protocols/responses.ts";
import type { Endpoint, Protocol, Request, Response } from "./turn.ts";
export { anthropic, chat, responses };
export { find, parseCatalog, source, estimateCost, unsupported, type Catalog, type Model } from "./catalog.ts";
export { ProviderError } from "./turn.ts";
export { overflowed, withRetries, type RetryPolicy } from "./retry.ts";
export type { Call, Diagnostics, Limits, Outcome, Endpoint, Key, Message, Native, Protocol, Provider, Request, Response, ToolSpec, Usage, } from "./turn.ts";
/** Bind a model and an explicit credential. Custom providers need a trusted base URL. */
export type Connection = {
    provider: "openai" | "anthropic" | "chatgpt" | "custom";
    model: string;
    apiKey: Endpoint["key"];
    baseURL?: string;
    protocol?: Protocol;
    namespace?: string;
    limits?: Endpoint["limits"];
    fetch?: Endpoint["fetch"];
};
type Turn = Omit<Request, "instructions" | "model" | "tools"> & Partial<Pick<Request, "instructions" | "tools">>;
/** Construct a stateless client. Pass the messages to include on every turn. */
export declare function connect(settings: Connection): {
    complete: (input: Turn) => Promise<Response>;
    /** Parse and validate one final JSON answer. The caller's parser must throw on invalid values. */
    structured<T>(input: Omit<Turn, "schema" | "tools" | "strictSchema"> & {
        schema: object;
        mode?: "native" | "prompt";
        parse: (value: unknown) => T;
    }): Promise<{
        value: T;
        response: Response;
    }>;
};
