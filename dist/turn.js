// A turn carries the transcript and tools supplied by the caller.
/** Provider or transport failure. Local failures use status 0. */
export class ProviderError extends Error {
    status;
    code;
    /** Seconds the provider asked to wait before retrying, from Retry-After. */
    retryAfter;
    constructor(message, status = 0, code = "", retryAfter) {
        super(message);
        this.name = "ProviderError";
        this.status = status;
        this.code = code;
        this.retryAfter = retryAfter;
    }
}
