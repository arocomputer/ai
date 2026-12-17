import { anthropic } from "./anthropic.ts";
import { chat } from "./chat.ts";
import { responses } from "./responses.ts";
import type { Endpoint, Protocol, Request, Response } from "./stream.ts";
export { anthropic, chat, responses };
export { find, parseCatalog, source, type Catalog, type Model } from "./catalog.ts";
export { ProviderError, overflowed, withRetries } from "./stream.ts";
export type { Call, Endpoint, Key, Message, Native, Protocol, Provider, Request, Response, RetryPolicy, ToolSpec, Usage } from "./stream.ts";
/** Bind a model and an explicit credential. Custom providers need a trusted base URL. */
export type Connection = {
    provider: "openai" | "anthropic" | "chatgpt" | "custom";
    model: string;
    apiKey: Endpoint["key"];
    baseURL?: string;
    protocol?: Protocol;
    namespace?: string;
    fetch?: Endpoint["fetch"];
};
/** Construct a stateless client. Pass the messages to include on every turn. */
export declare function connect(settings: Connection): {
    complete(input: Omit<Request, "instructions" | "model" | "tools"> & Partial<Pick<Request, "instructions" | "tools">>): Promise<Response>;
};
