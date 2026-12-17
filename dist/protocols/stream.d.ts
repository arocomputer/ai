import { type Endpoint, type Request, type Response } from "../turn.ts";
export type Stream = AsyncIterable<{
    event: string;
    data: any;
}>;
export declare function send(endpoint: Endpoint, path: string, auth: (key: string) => Record<string, string>, req: Request, body: object, decode: (stream: Stream, onText: Request["onText"]) => Promise<Response>): Promise<Response>;
