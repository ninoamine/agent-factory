import http from "node:http";
import https from "node:https";
import { StringDecoder } from "node:string_decoder";
import type { AnswerStats, FoundServer, ModelInfo } from "../shared/types.ts";
import type { StoredConnection } from "./settings.ts";

/** An error whose message is written for the person using the app. */
export class ModelError extends Error {}

/** Where local model servers listen unless told otherwise. */
export const KNOWN_SERVERS = [
  { name: "colibri", baseUrl: "http://127.0.0.1:8000/v1" },
  { name: "Ollama", baseUrl: "http://127.0.0.1:11434/v1" },
  { name: "LM Studio", baseUrl: "http://127.0.0.1:1234/v1" },
];

const LIST_TIMEOUT = 5_000;
/** Reading a long prompt on a laptop CPU can take many minutes (R10). */
export const IDLE_TIMEOUT = 15 * 60_000;
const MAX_BODY = 8 << 20;

/** Accepts what people type: no scheme, a trailing slash, no /v1. */
export function normalizeBaseUrl(input: string): string {
  let text = input.trim();
  if (!text) throw new ModelError("Type the address of the model server, for example http://127.0.0.1:8000.");
  if (!/^[a-z][a-z0-9+.-]*:\/\//i.test(text)) text = `http://${text}`;
  let url: URL;
  try {
    url = new URL(text);
  } catch {
    throw new ModelError(`"${input.trim()}" is not a valid address. Example: http://127.0.0.1:8000.`);
  }
  if (url.protocol !== "http:" && url.protocol !== "https:") throw new ModelError("The address must start with http:// or https://.");
  if (url.username || url.password) throw new ModelError("Put the API key in its own field, not in the address.");
  const path = url.pathname.replace(/\/+$/, "").replace(/\/(chat\/completions|models)$/, "");
  return url.origin + (path === "" ? "/v1" : path);
}

interface Call {
  baseUrl: string;
  path: string;
  apiKey?: string;
  body?: unknown;
  signal?: AbortSignal;
  idleTimeout: number;
}

/**
 * One HTTP request. It uses node:http because fetch gives up after five minutes
 * without a header, which a local model reading a long prompt can exceed.
 */
function call(c: Call): Promise<http.IncomingMessage> {
  const url = new URL(c.baseUrl + c.path);
  const payload = c.body === undefined ? undefined : JSON.stringify(c.body);
  return new Promise((resolve, reject) => {
    const req = (url.protocol === "https:" ? https : http).request(url, {
      method: payload === undefined ? "GET" : "POST",
      headers: {
        accept: "application/json, text/event-stream",
        ...(payload !== undefined && { "content-type": "application/json", "content-length": Buffer.byteLength(payload) }),
        ...(c.apiKey && { authorization: `Bearer ${c.apiKey}` }),
      },
      ...(c.signal && { signal: c.signal }),
      agent: false,
    });
    let response: http.IncomingMessage | undefined;
    // Once the answer has started, only destroying the response keeps the reason.
    req.setTimeout(c.idleTimeout, () => (response ?? req).destroy(new IdleError()));
    req.on("response", (res) => resolve((response = res)));
    req.on("error", reject);
    req.end(payload);
  });
}

class IdleError extends Error {}

async function readAll(res: http.IncomingMessage): Promise<string> {
  const chunks: Buffer[] = [];
  let size = 0;
  for await (const chunk of res) {
    size += (chunk as Buffer).length;
    if (size > MAX_BODY) throw new ModelError("The server's answer is too large to be a model server's.");
    chunks.push(chunk as Buffer);
  }
  return Buffer.concat(chunks).toString("utf8");
}

/** Turns a network failure into something the person can act on (R11). */
function explain(err: unknown, baseUrl: string, idleTimeout: number): Error {
  if (err instanceof ModelError || (err as Error).name === "AbortError") return err as Error;
  const host = new URL(baseUrl).host;
  if (err instanceof IdleError) {
    const wait = idleTimeout >= 60_000 ? `${Math.round(idleTimeout / 60_000)} minutes` : `${Math.round(idleTimeout / 1000)} seconds`;
    return new ModelError(`${host} sent nothing for ${wait}. Check that the model server is still working, then try again.`);
  }
  const code = (err as NodeJS.ErrnoException).code;
  if (code === "ECONNREFUSED") return new ModelError(`Nothing is listening at ${host}. Start the model server, then try again.`);
  if (code === "ENOTFOUND" || code === "EAI_AGAIN") return new ModelError(`The address ${host} was not found. Check the spelling.`);
  if (code === "ECONNRESET") return new ModelError(`${host} closed the connection before it finished. It may have run out of memory; check its window or log.`);
  return new ModelError(`Could not reach ${host}: ${(err as Error).message}`);
}

function serverMessage(body: string): { message: string; code: string } {
  try {
    const e = (JSON.parse(body) as { error?: unknown }).error;
    if (typeof e === "string") return { message: e, code: "" };
    if (e && typeof e === "object") {
      const o = e as { message?: unknown; code?: unknown };
      return { message: String(o.message ?? ""), code: String(o.code ?? "") };
    }
  } catch {
    // not JSON: fall through to the raw text
  }
  return { message: body.trim(), code: "" };
}

function statusError(status: number, body: string, c: { baseUrl: string; model?: string; apiKey?: string }): ModelError {
  const host = new URL(c.baseUrl).host;
  let { message, code } = serverMessage(body);
  if (c.apiKey) message = message.replaceAll(c.apiKey, "[key]");
  message = message.slice(0, 300);
  if (status === 401 || status === 403) return new ModelError(`${host} rejected the API key. Enter the right key under Model.`);
  if (code === "context_length_exceeded" || /context.{0,20}(length|window|exceed)/i.test(message)) {
    return new ModelError(`The message is too long for this model. Shorten it, or start the server with a larger context. (${message})`);
  }
  if (status === 404) {
    return new ModelError(c.model ? `${host} has no model named "${c.model}". Connect again to pick one it offers.` : `${host} answers, but not like a model server. Check the address.`);
  }
  if (status === 429) return new ModelError(`${host} is busy or over its limit. Wait a moment, then try again.`);
  if (status === 503) return new ModelError(`${host} is still loading its model. Wait a moment, then try again.`);
  return new ModelError(`${host} answered with an error (HTTP ${status})${message ? `: ${message}` : "."}`);
}

export interface ModelList {
  models: ModelInfo[];
  /** The server software, when the answer tells it. */
  software?: string;
}

/** Asks a server which models it offers. It never runs a model (R12). */
export async function listModels(baseUrl: string, apiKey?: string, timeout = LIST_TIMEOUT): Promise<ModelList> {
  try {
    // The signal bounds the whole exchange; the idle timer alone would let a slow trickle run on.
    const signal = AbortSignal.timeout(timeout * 2);
    const res = await call({ baseUrl, path: "/models", ...(apiKey && { apiKey }), idleTimeout: timeout, signal });
    const body = await readAll(res);
    if (res.statusCode !== 200) throw statusError(res.statusCode ?? 0, body, { baseUrl, ...(apiKey && { apiKey }) });
    let data: unknown;
    try {
      data = (JSON.parse(body) as { data?: unknown }).data;
    } catch {
      data = undefined;
    }
    if (!Array.isArray(data)) throw new ModelError(`${new URL(baseUrl).host} answers, but not like a model server. Check the address.`);
    const models: ModelInfo[] = [];
    let software: string | undefined;
    for (const m of data as Record<string, unknown>[]) {
      if (typeof m?.id !== "string") continue;
      const context = m.context_length ?? m.max_model_len;
      models.push({ id: m.id, ...(typeof context === "number" && { contextLength: context }) });
      if (m.owned_by === "colibri") software = "colibri";
    }
    return { models, ...(software && { software }) };
  } catch (err) {
    if ((err as Error).name === "AbortError" || (err as Error).name === "TimeoutError") throw explain(new IdleError(), baseUrl, timeout * 2);
    throw explain(err, baseUrl, timeout);
  }
}

/** Looks for model servers at the given addresses, all at once (R3). */
export async function findServers(known = KNOWN_SERVERS): Promise<FoundServer[]> {
  const found = await Promise.all(
    known.map(async ({ name, baseUrl }): Promise<FoundServer | null> => {
      try {
        const { models, software } = await listModels(baseUrl, undefined, 1500);
        return { name: software ?? name, baseUrl, models };
      } catch {
        return null;
      }
    }),
  );
  return found.filter((s) => s !== null);
}

export interface ChatHandlers {
  onText(text: string): void;
  onThinking(text: string): void;
  signal: AbortSignal;
}

interface Chunk {
  choices?: { delta?: { content?: string | null; reasoning_content?: string | null; reasoning?: string | null }; finish_reason?: string | null }[];
  usage?: { prompt_tokens?: number; completion_tokens?: number } | null;
  error?: unknown;
}

/** Sends one message and streams the answer (R7 to R11). */
export async function chat(c: StoredConnection, prompt: string, h: ChatHandlers, idleTimeout = IDLE_TIMEOUT): Promise<AnswerStats> {
  const started = performance.now();
  const seconds = () => (performance.now() - started) / 1000;
  let first: number | undefined;
  let usage: Chunk["usage"];
  let finish: string | null | undefined;
  let ended = false;
  try {
    const res = await call({
      baseUrl: c.baseUrl,
      path: "/chat/completions",
      ...(c.apiKey && { apiKey: c.apiKey }),
      body: { model: c.model, stream: true, stream_options: { include_usage: true }, messages: [{ role: "user", content: prompt }] },
      signal: h.signal,
      idleTimeout,
    });
    if (res.statusCode !== 200) throw statusError(res.statusCode ?? 0, await readAll(res), c);
    for await (const data of events(res)) {
      if (data === "[DONE]") {
        ended = true;
        break;
      }
      let chunk: Chunk;
      try {
        chunk = JSON.parse(data) as Chunk;
      } catch {
        throw new ModelError("The model server sent an answer that could not be read. Try again.");
      }
      if (chunk.error) throw new ModelError(`The model server stopped: ${serverMessage(data).message.slice(0, 300) || "no reason given"}`);
      if (chunk.usage) usage = chunk.usage;
      const choice = chunk.choices?.[0];
      const thinking = choice?.delta?.reasoning_content ?? choice?.delta?.reasoning;
      const text = choice?.delta?.content;
      if (thinking || text) first ??= seconds();
      if (thinking) h.onThinking(thinking);
      if (text) h.onText(text);
      finish = choice?.finish_reason ?? finish;
    }
  } catch (err) {
    h.signal.throwIfAborted();
    throw explain(err, c.baseUrl, idleTimeout);
  }
  h.signal.throwIfAborted();
  if (finish === "length") throw new ModelError("The answer was cut off: the model reached its length limit. Ask for something shorter, or start the server with a larger context.");
  if (!ended && !finish) throw new ModelError("The answer stopped before it was finished. Check the model server, then try again.");
  return {
    seconds: seconds(),
    ...(first !== undefined && { firstTokenSeconds: first }),
    ...(typeof usage?.prompt_tokens === "number" && { promptTokens: usage.prompt_tokens }),
    ...(typeof usage?.completion_tokens === "number" && { answerTokens: usage.completion_tokens }),
  };
}

/** The data of each server-sent event. Comments and other fields are skipped. */
async function* events(res: http.IncomingMessage): AsyncGenerator<string> {
  const decoder = new StringDecoder("utf8");
  let buffer = "";
  for await (const chunk of res) {
    buffer += decoder.write(chunk as Buffer);
    const lines = buffer.split("\n");
    buffer = lines.pop() ?? "";
    for (const line of lines) if (line.startsWith("data:")) yield line.slice(5).trim();
  }
  if (buffer.startsWith("data:")) yield buffer.slice(5).trim();
}
