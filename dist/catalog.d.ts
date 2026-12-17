import type { Protocol } from "./stream.ts";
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
type ModelEntry = {
    id: string;
    name: string;
    tool_call?: boolean;
    reasoning?: boolean;
    limit?: {
        context?: number;
        output?: number;
    };
    cost?: {
        input?: number;
        output?: number;
    };
    provider?: {
        npm?: string;
        api?: string;
    };
};
/** A resolved catalog model: where, how, and what it can do. */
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
    cost?: {
        input?: number;
        output?: number;
    };
    tools?: boolean;
    reasoning: boolean;
};
/**
 * Endpoints for SDK packages the catalog names without an address. All but the first two serve
 * OpenAI-compatible chat completions there.
 */
export declare const endpoints: Record<string, string>;
/** Validate a models.dev document from a caller-selected source. */
export declare function parseCatalog(value: unknown): Catalog;
/** Resolve provider/model, including model-specific routes and nested model IDs. */
export declare function find(catalog: Catalog, name: string): Model;
export {};
