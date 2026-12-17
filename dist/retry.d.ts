import { ProviderError, type Provider } from "./turn.ts";
/** How long retries may take in total, and how slow a failed attempt may be and still be retried. */
export type RetryPolicy = {
    budget: number;
    slow: number;
    maxAttempts?: number;
};
/** Honor Retry-After within the time budget. Never replay text already delivered to a caller. */
export declare function withRetries(p: Provider, onRetry?: (attempt: number, err: ProviderError) => void, policy?: RetryPolicy): Provider;
/** True when an error says the conversation no longer fits the model's context window. */
export declare function overflowed(err: unknown): boolean;
