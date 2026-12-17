import { type Call, type Native, type Response } from "../turn.ts";
export declare function invalid(message: string): never;
type Result = {
    text: string;
    calls: Call[];
    native?: Native;
    model?: string;
    stop: string;
    incomplete?: string;
    input?: number;
    output?: number;
    cached?: number;
    cacheWrite?: number;
};
/** Keep incomplete results out of executable call batches and native call replay. */
export declare function result(r: Result): Response;
export {};
