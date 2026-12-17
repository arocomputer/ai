import type { Protocol, Response } from "./turn.ts";
export declare const source = "https://models.dev/api.json";
/** models.dev's api.json: providers by id, each with its models by id. */
export type Catalog = Record<string, Entry>;
type Entry = {
    id: string;
    name: string;
    env?: string[];
    npm?: string;
    api?: string;
    models: Record<string, ModelEntry>;
};
type Prices = {
    input?: number;
    output?: number;
    cache_read?: number;
    cache_write?: number;
    tiers?: unknown;
    context_over_200k?: unknown;
    reasoning?: number;
};
type ModelEntry = {
    id: string;
    name: string;
    tool_call?: boolean;
    structured_output?: boolean;
    reasoning?: boolean;
    limit?: {
        context?: number;
        output?: number;
    };
    cost?: Prices;
    provider?: {
        npm?: string;
        api?: string;
    };
};
export type Model = {
    provider: string;
    id: string;
    name: string;
    protocol: Protocol;
    baseURL: string;
    /** Environment variables that may hold the provider's credential, in order. */
    env: string[];
    context?: number;
    output?: number;
    cost?: Prices;
    tools?: boolean;
    structured?: boolean;
    reasoning: boolean;
};
/** Fallback URLs for models.dev entries that only specify the SDK. */
export declare const endpoints: Record<string, string>;
/** Validate a models.dev document from a caller-selected source. */
export declare function parseCatalog(value: unknown): Catalog;
/** Resolve provider/model, including model-specific routes and nested model IDs. */
export declare function find(catalog: Catalog, name: string): Model;
/** Explain unmet requirements without selecting another provider or route. */
export declare function unsupported(model: Model, needs: {
    tools?: boolean;
    structured?: boolean;
    context?: number;
    output?: number;
}): string[];
/** Estimate a flat USD text-token charge. Unreported counts or ambiguous rates have no estimate. */
export declare function estimateCost(model: Model, turn: Pick<Response, "usage" | "usageKnown">): number | undefined;
export {};
