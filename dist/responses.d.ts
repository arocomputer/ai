import { type Endpoint, type Provider } from "./stream.ts";
/**
 * A Responses client. With `namespace`, the tools are offered grouped under that name, as
 * ChatGPT's plan route requires.
 */
export declare function responses(endpoint: Endpoint, reasoning?: boolean, namespace?: string): Provider;
