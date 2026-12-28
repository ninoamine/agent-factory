import http from "node:http";
import https from "node:https";
import { StringDecoder } from "node:string_decoder";
import type { AnswerStats, ModelInfo } from "../shared/types.ts";
import { IdleError, ModelError, serverMessage, statusError } from "./errors.ts";
import type { ChatHandlers, ModelList, Server } from "./model.ts";
import type { StoredConnection } from "./settings.ts";

/** The OpenAI-compatible protocol, which most providers and every local server speak. */

const MAX_BODY = 8 << 20;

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
    req.setTimeout(c.idleTimeout, () => (response ?? req).destroy(new IdleError(c.idleTimeout)));
    req.on("response", (res) => resolve((response = res)));
    req.on("error", reject);
    req.end(payload);
  });
}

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

/** Some lists say which models cannot chat (Mistral, OpenRouter, Groq). Without a word, a model stays in. */
function canChat(m: Record<string, any>): boolean {
  const output = m.architecture?.output_modalities;
  return m.capabilities?.completion_chat !== false && m.active !== false && (!Array.isArray(output) || output.includes("text"));
}

export async function listModels({ baseUrl, apiKey }: Server, timeout: number, signal: AbortSignal): Promise<ModelList> {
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
  const models = new Map<string, ModelInfo>();
  let software: string | undefined;
  for (const m of data as Record<string, unknown>[]) {
    if (typeof m?.id !== "string" || !canChat(m)) continue;
    const context = m.context_length ?? m.max_model_len ?? m.max_context_length ?? m.context_window;
    models.set(m.id, { id: m.id, ...(typeof context === "number" && { contextLength: context }) });
    if (m.owned_by === "colibri") software = "colibri";
  }
  return { models: [...models.values()], ...(software && { software }) };
}

type Part = { type?: string; text?: string; thinking?: Part[] };

interface Chunk {
  choices?: { delta?: { content?: string | Part[] | null; reasoning_content?: string | null; reasoning?: string | null }; finish_reason?: string | null }[];
  usage?: { prompt_tokens?: number; completion_tokens?: number; completion_tokens_details?: { reasoning_tokens?: number } | null } | null;
  error?: unknown;
}

const joined = (parts: Part[] | undefined): string => (parts ?? []).map((p) => p.text ?? "").join("");

/** Asks for token counts, and asks again without them when the server does not know that option. */
async function ask(c: StoredConnection, prompt: string, signal: AbortSignal, idleTimeout: number): Promise<http.IncomingMessage> {
  const body = { model: c.model, stream: true, messages: [{ role: "user", content: prompt }] };
  const send = (extra: object) =>
    call({ baseUrl: c.baseUrl, path: "/chat/completions", ...(c.apiKey && { apiKey: c.apiKey }), body: { ...body, ...extra }, signal, idleTimeout });
  let res = await send({ stream_options: { include_usage: true } });
  if (res.statusCode === 200) return res;
  let text = await readAll(res);
  if ((res.statusCode === 400 || res.statusCode === 422) && text.includes("stream_options")) {
    res = await send({});
    if (res.statusCode === 200) return res;
    text = await readAll(res);
  }
  throw statusError(res.statusCode ?? 0, text, c);
}

export async function chat(c: StoredConnection, prompt: string, h: ChatHandlers, idleTimeout: number): Promise<AnswerStats> {
  const started = performance.now();
  const seconds = () => (performance.now() - started) / 1000;
  let first: number | undefined;
  let reasoned = false;
  let usage: Chunk["usage"];
  let finish: string | null | undefined;
  let ended = false;
  for await (const data of events(await ask(c, prompt, h.signal, idleTimeout))) {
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
    const content = choice?.delta?.content;
    const parts = Array.isArray(content) ? content : undefined; // Mistral's reasoning models
    const thinking = choice?.delta?.reasoning_content ?? choice?.delta?.reasoning ?? parts?.map((p) => joined(p.thinking)).join("");
    const text = parts ? joined(parts) : (content as string | null | undefined);
    if (thinking || text) first ??= seconds();
    if (thinking) {
      reasoned = true;
      h.onThinking(thinking);
    }
    if (text) h.onText(text);
    finish = choice?.finish_reason ?? finish;
  }
  h.signal.throwIfAborted();
  if (finish === "length") throw new ModelError("The answer was cut off: the model reached its length limit. Ask for something shorter, or use a larger context.");
  if (finish === "content_filter") throw new ModelError("The provider's safety filter stopped this answer. Word the message differently, or pick another model.");
  if (!ended && !finish) throw new ModelError("The answer stopped before it was finished. Check the model server, then try again.");
  const hidden = reasoned ? undefined : usage?.completion_tokens_details?.reasoning_tokens;
  return {
    seconds: seconds(),
    ...(first !== undefined && { firstTokenSeconds: first }),
    ...(typeof usage?.prompt_tokens === "number" && { promptTokens: usage.prompt_tokens }),
    ...(typeof usage?.completion_tokens === "number" && { answerTokens: usage.completion_tokens }),
    ...(hidden && { hiddenTokens: hidden }),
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
