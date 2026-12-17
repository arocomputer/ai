// Public entry point for application-owned model turns. No tools or credentials are discovered.
import { anthropic } from "./protocols/anthropic.js";
import { chat } from "./protocols/chat.js";
import { responses } from "./protocols/responses.js";
import { endpoints } from "./catalog.js";
export { anthropic, chat, responses };
export { find, parseCatalog, source, estimateCost, unsupported } from "./catalog.js";
export { ProviderError } from "./turn.js";
export { overflowed, withRetries } from "./retry.js";
const openai = endpoints["@ai-sdk/openai"];
const defaults = {
    openai: { baseURL: openai, protocol: "responses" },
    chatgpt: { baseURL: openai, protocol: "responses" },
    anthropic: { baseURL: endpoints["@ai-sdk/anthropic"], protocol: "anthropic" },
    custom: { baseURL: "", protocol: "chat" },
};
/** Construct a stateless client. Pass the messages to include on every turn. */
export function connect(settings) {
    const { provider, model, apiKey, namespace } = settings;
    if (!model.trim())
        throw new Error("A model is required");
    const { baseURL = defaults[provider].baseURL, protocol = defaults[provider].protocol } = settings;
    if (!baseURL)
        throw new Error("A custom provider requires a base URL");
    if (provider === "chatgpt" && (baseURL !== openai || protocol !== "responses" || !namespace))
        throw new Error("ChatGPT requires the public Responses endpoint and an application namespace");
    const endpoint = { baseURL, key: apiKey, fetch: settings.fetch, limits: settings.limits };
    const client = protocol === "anthropic"
        ? anthropic(endpoint)
        : protocol === "chat"
            ? chat(endpoint)
            : responses(endpoint, baseURL === openai, namespace);
    function complete(input) {
        return client.complete({ instructions: "", tools: [], ...input, model });
    }
    return {
        complete,
        /** Parse and validate one final JSON answer. The caller's parser must throw on invalid values. */
        async structured(input) {
            const { schema, parse, mode = "native", ...rest } = input;
            const response = await complete(mode === "native"
                ? { ...rest, tools: [], schema, strictSchema: true }
                : {
                    ...rest,
                    tools: [],
                    instructions: (rest.instructions ?? "") + "\nReturn only JSON matching " + JSON.stringify(schema),
                });
            if (response.outcome !== "text" || response.incomplete || response.message.calls.length)
                throw new Error("Expected a complete JSON answer, received " + response.outcome);
            let value;
            try {
                value = JSON.parse(response.message.text);
            }
            catch {
                throw new Error("Invalid JSON answer");
            }
            return { value: parse(value), response };
        },
    };
}
