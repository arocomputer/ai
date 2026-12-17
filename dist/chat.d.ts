import { type Endpoint, type Provider } from "./stream.ts";
/** Create a streaming client for one trusted endpoint. */
export declare function chat(endpoint: Endpoint): Provider;
