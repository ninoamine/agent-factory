import http from "node:http";

export interface FakeModel {
  /** Request bodies received by /chat/completions. */
  requests: Record<string, unknown>[];
  /** Authorization headers received, one per request to any path. */
  keys: (string | undefined)[];
  /** Answers whose client went away before the end. */
  aborted: number;
  baseUrl: string;
  close(): Promise<void>;
}

export interface FakeOptions {
  port?: number;
  models?: Record<string, unknown>[];
  /** Milliseconds between two pieces of the answer. */
  delay?: number;
  /** Replaces the scripted answer: write anything to the response. */
  answer?: (body: Record<string, unknown>, res: http.ServerResponse, req: http.IncomingMessage) => void | Promise<void>;
  requireKey?: string;
}

export const sse = (data: unknown): string => `data: ${typeof data === "string" ? data : JSON.stringify(data)}\n\n`;
export const delta = (d: Record<string, unknown>, finish: string | null = null): string => sse({ choices: [{ index: 0, delta: d, finish_reason: finish }] });

const THINKING = "The user wants to know if the connection works. I will answer in one sentence.";
const ANSWER =
  "The connection works. This is a practice answer: it comes from a script, not from a real model, so it is free and always the same.\n\nConnect a model to get real answers.";

/** A stand-in for a model server. It speaks the same protocol as colibri and costs nothing to run. */
export async function startFakeModel(options: FakeOptions = {}): Promise<FakeModel> {
  const models = options.models ?? [{ id: "practice-model", object: "model", owned_by: "agent-factory", context_length: 32768 }];
  const fake: Omit<FakeModel, "baseUrl" | "close"> = { requests: [], keys: [], aborted: 0 };
  const server = http.createServer(async (req, res) => {
    fake.keys.push(req.headers.authorization);
    if (options.requireKey && req.headers.authorization !== `Bearer ${options.requireKey}`) {
      res.writeHead(401, { "content-type": "application/json" }).end(JSON.stringify({ error: { message: "bad key" } }));
      return;
    }
    if (req.method === "GET" && req.url === "/v1/models") {
      res.writeHead(200, { "content-type": "application/json" }).end(JSON.stringify({ object: "list", data: models }));
      return;
    }
    if (req.method !== "POST" || req.url !== "/v1/chat/completions") {
      res.writeHead(404).end();
      return;
    }
    let text = "";
    for await (const chunk of req) text += chunk;
    const body = JSON.parse(text) as Record<string, unknown>;
    fake.requests.push(body);
    res.on("close", () => {
      if (!res.writableFinished) fake.aborted++;
    });
    if (options.answer) {
      await options.answer(body, res, req);
      return;
    }
    res.writeHead(200, { "content-type": "text/event-stream" });
    const pieces = [
      ...THINKING.split(/(?<= )/).map((t) => delta({ reasoning_content: t })),
      ...ANSWER.split(/(?<=\s)/).map((t) => delta({ content: t })),
      delta({}, "stop"),
      sse({ choices: [], usage: { prompt_tokens: 12, completion_tokens: 58 } }),
      sse("[DONE]"),
    ];
    for (const piece of pieces) {
      if (res.destroyed) return;
      res.write(piece);
      if (options.delay) await new Promise((r) => setTimeout(r, options.delay));
    }
    res.end();
  });
  await new Promise<void>((resolve, reject) => {
    server.once("error", reject);
    server.listen(options.port ?? 0, "127.0.0.1", resolve);
  });
  const { port } = server.address() as { port: number };
  return Object.assign(fake, {
    baseUrl: `http://127.0.0.1:${port}/v1`,
    close: () =>
      new Promise<void>((resolve) => {
        server.close(() => resolve());
        server.closeAllConnections();
      }),
  });
}
