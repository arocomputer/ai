export declare const usagePage = "https://chatgpt.com/settings/usage";
/** The saved sign-in. Tokens are gone after signing out; the client id stays for next time. */
export type Account = {
    client_id: string;
    subject: string;
    email?: string;
    id_token?: string;
    access_token?: string;
    refresh_token?: string;
    /** Milliseconds since the epoch. */
    expires_at?: number;
    scopes?: string[];
};
/** A sign-in in progress: the address to open, and how to finish it. */
export type Attempt = {
    url: string;
    /** The 127.0.0.1 port the browser returns to. */
    port: number;
    /** Resolves when the browser comes back to the 127.0.0.1 callback. */
    callback: Promise<string>;
    /** Finishes with the address the browser landed on, from the callback or pasted. */
    finish(address: string): Promise<Account>;
    close(): void;
};
/** A pasted callback can be corrected without replacing the active OAuth attempt. */
export declare class CallbackError extends Error {
}
/** Starts a sign-in: listens on a loopback port and builds the authorization address. */
export declare function begin(options: {
    app: string;
    hostId: string;
    previous?: Account;
    testOrigin?: string;
}): Promise<Attempt>;
/** Refresh under the caller's account lock and persist the returned rotation before reuse. */
export declare function refresh(account: Account, testOrigin?: string): Promise<Account>;
/** Revoke a rotating token. Forget local tokens even when OpenAI cannot confirm revocation. */
export declare function revoke(a: Account, testOrigin?: string): Promise<boolean>;
/** Visible models for this specific account, in the order the service provides. */
export declare function models(accessToken: string, testOrigin?: string): Promise<{
    slug: string;
    name: string;
}[]>;
