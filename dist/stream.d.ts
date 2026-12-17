/** One entry of a conversation, independent of the protocol that produced it. */
export type Message = {
    role: "user";
    text: string;
} | {
    role: "assistant";
    text: string;
    calls: Call[];
    native?: Native;
} | {
    role: "tool";
    id: string;
    name: string;
    output: string;
};
/** A tool call the model made; `arguments` is the JSON text it produced. */
export type Call = {
    id: string;
    name: string;
    arguments: string;
};
/**
 * The provider's own items for an assistant message, replayed verbatim only to the same
 * protocol: Responses' encrypted reasoning, Anthropic's signed thinking blocks.
 */
export type Native = {
    protocol: Protocol;
    items: unknown[];
};
/** Wire formats understood by the built-in clients. */
export type Protocol = "responses" | "chat" | "anthropic";
/** A function the model may call, with a JSON Schema for its arguments. */
export type ToolSpec = {
    name: string;
    description: string;
    parameters: object;
};
/** Token counts. `cached` is the part of `input` served from the provider's cache. */
export type Usage = {
    input: number;
    output: number;
    cached: number;
};
/** One model turn to send. */
export type Request = {
    model: string;
    instructions: string;
    messages: Message[];
    tools: ToolSpec[];
    effort?: string;
    /** A JSON Schema the final answer must match. */
    schema?: object;
    /** Most output tokens; required by Anthropic, optional elsewhere. */
    maxOutput?: number;
    /** A stable id for the conversation, which gateways use to route and cache. */
    session?: string;
    /** Receives text as it arrives. Only the completed response supplies tool calls. */
    onText?: (delta: string) => void;
    signal?: AbortSignal;
};
/**
 * What one turn produced. `incomplete` names why the model stopped before finishing, such as
 * running out of output tokens.
 */
export type Response = {
    message: Extract<Message, {
        role: "assistant";
    }>;
    usage: Usage;
    incomplete?: string;
};
/** Completes one model turn. Implementations retry nothing; see `withRetries`. */
export type Provider = {
    complete(req: Request): Promise<Response>;
};
/** A failure the provider reported. `status` is 0 when no HTTP response arrived. */
export declare class ProviderError extends Error {
    status: number;
    code: string;
    /** Seconds the provider asked to wait before retrying, from Retry-After. */
    retryAfter?: number;
    constructor(message: string, status?: number, code?: string, retryAfter?: number);
}
/**
 * A credential: a fixed key, or a function that returns a current token, asked to renew it
 * when the provider has refused the last one.
 */
export type Key = string | ((renew: boolean) => Promise<string>);
/** Where a protocol client sends its requests and with what credential. */
export type Endpoint = {
    baseURL: string;
    key: Key;
    userAgent?: string;
    /** Optional application transport for budgets or offline tests. */
    fetch?: (url: string, init: RequestInit) => Promise<globalThis.Response>;
};
/**
 * POSTs a request to `path` with the endpoint's credential, in the headers `auth` makes from it.
 * A renewable credential the provider refuses (401) is renewed and the request sent once more.
 */
export declare function send(endpoint: Endpoint, path: string, auth: (key: string) => Record<string, string>, req: Request, body: object): Promise<globalThis.Response>;
/** Yields each server-sent event's name and parsed JSON data. Ignore comments and the [DONE] sentinel. */
export declare function events(res: globalThis.Response): AsyncGenerator<{
    event: string;
    data: any;
}>;
/** How long retries may take in total, and how slow a failed attempt may be and still be retried. */
export type RetryPolicy = {
    budget: number;
    slow: number;
};
/**
 * Wraps a provider so transient failures (no response, 408, 429, 5xx, 529) are retried with
 * backoff, or after the wait the provider asked for. Retries stop once the total budget is
 * spent (a provider asking for longer than that isn't retried at all), and a failure that
 * itself took longer than `slow` is not retried, so one slow outage can't multiply into
 * minutes. `onRetry` hears each retry before its wait.
 */
export declare function withRetries(p: Provider, onRetry?: (attempt: number, err: ProviderError) => void, policy?: RetryPolicy): Provider;
/** True when an error says the conversation no longer fits the model's context window. */
export declare function overflowed(err: unknown): boolean;
