import { type Endpoint, type Provider } from "../turn.ts";
/** Supply a tool namespace for ChatGPT plan access. */
export declare function responses(endpoint: Endpoint, reasoning?: boolean, namespace?: string): Provider;
