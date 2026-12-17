// Public entry point for application-owned model turns. No tools or credentials are discovered.
import { anthropic } from "./anthropic.js";
import { chat } from "./chat.js";
import { responses } from "./responses.js";
import { endpoints } from "./catalog.js";
export { anthropic, chat, responses };
export { find, parseCatalog, source } from "./catalog.js";
export { ProviderError, overflowed, withRetries } from "./stream.js";
/** Construct a stateless client. Pass the messages to include on every turn. */
export function connect(settings) {
    const { provider, model, apiKey, namespace } = settings;
    if (!model.trim())
        throw new Error("A model is required");
    const openai = endpoints["@ai-sdk/openai"];
    const baseURL = settings.baseURL ?? (provider === "custom" ? "" : provider === "anthropic" ? endpoints["@ai-sdk/anthropic"] : openai);
    if (!baseURL)
        throw new Error("A custom provider requires a base URL");
    const protocol = settings.protocol ?? (provider === "anthropic" ? "anthropic" : provider === "custom" ? "chat" : "responses");
    if (provider === "chatgpt" && (baseURL !== openai || protocol !== "responses" || !namespace))
        throw new Error("ChatGPT requires the public Responses endpoint and an application namespace");
    const endpoint = { baseURL, key: apiKey, fetch: settings.fetch };
    const client = protocol === "anthropic" ? anthropic(endpoint)
        : protocol === "chat" ? chat(endpoint)
            : responses(endpoint, baseURL === openai, namespace);
    return {
        complete(input) {
            return client.complete({ instructions: "", tools: [], ...input, model });
        },
    };
}
