import { readFile } from "node:fs/promises";
import http from "node:http";
import { basename, extname, join, normalize, sep } from "node:path";
import { type Api, providerAt } from "../shared/providers.ts";
import { parseSpec, readAnswer, type SpecStatus } from "../shared/spec.ts";
import type { AppState, ConnectionStatus, FoundServer, TryEvent } from "../shared/types.ts";
import { ModelError } from "./errors.ts";
import { chat, findServers, KNOWN_SERVERS, listModels, normalizeBaseUrl } from "./model.ts";
import { draftPrompt, revisePrompt } from "./prompts.ts";
import { publicConnection, type Settings, type StoredConnection } from "./settings.ts";
import { SpecError, Specs } from "./specs.ts";

export interface AppOptions {
  project: string;
  settings: Settings;
  version: string;
  /** Folder of the built UI. */
  ui: string;
  knownServers?: typeof KNOWN_SERVERS;
}

const MAX_REQUEST = 1 << 20;
const MAX_README = 6_000;
const LOOPBACK = new Set(["127.0.0.1", "localhost", "[::1]"]);
const TYPES: Record<string, string> = {
  ".html": "text/html; charset=utf-8",
  ".js": "text/javascript; charset=utf-8",
  ".css": "text/css; charset=utf-8",
  ".svg": "image/svg+xml",
};

class HttpError extends Error {
  readonly status: number;
  constructor(status: number, message: string) {
    super(message);
    this.status = status;
  }
}

/**
 * Refuses other sites (R2). Checking Host stops a site that points its own name
 * at 127.0.0.1; checking Origin stops a form or script on another site.
 */
function checkCaller(req: http.IncomingMessage): void {
  const host = req.headers.host ?? "";
  if (!LOOPBACK.has(host.replace(/:\d+$/, ""))) throw new HttpError(403, "This app only answers on this computer.");
  const origin = req.headers.origin;
  if (origin !== undefined && origin !== `http://${host}`) throw new HttpError(403, "Requests from other sites are refused.");
}

async function readJson(req: http.IncomingMessage): Promise<Record<string, unknown>> {
  // A cross-site form cannot send this type, so it doubles as a check on browsers that omit Origin.
  if (!req.headers["content-type"]?.startsWith("application/json")) throw new HttpError(415, "Send JSON.");
  const chunks: Buffer[] = [];
  let size = 0;
  for await (const chunk of req) {
    size += (chunk as Buffer).length;
    if (size > MAX_REQUEST) throw new HttpError(413, "The request is too large.");
    chunks.push(chunk as Buffer);
  }
  let data: unknown;
  try {
    data = JSON.parse(Buffer.concat(chunks).toString("utf8"));
  } catch {
    throw new HttpError(400, "The request is not valid JSON.");
  }
  if (typeof data !== "object" || data === null || Array.isArray(data)) throw new HttpError(400, "The request must be a JSON object.");
  return data as Record<string, unknown>;
}

function text(data: Record<string, unknown>, name: string): string {
  const v = data[name];
  if (v === undefined || v === null) return "";
  if (typeof v !== "string") throw new HttpError(400, `"${name}" must be text.`);
  return v.trim();
}

function status(data: Record<string, unknown>): SpecStatus {
  const v = text(data, "status");
  if (v !== "draft" && v !== "approved") throw new HttpError(400, `"status" must be draft or approved.`);
  return v;
}

function answers(data: Record<string, unknown>): { question: string; answer: string }[] {
  if (data.answers === undefined) return [];
  if (!Array.isArray(data.answers)) throw new HttpError(400, `"answers" must be a list.`);
  return data.answers.map((a: Record<string, unknown>) => ({ question: text(a ?? {}, "question"), answer: text(a ?? {}, "answer") })).filter((a) => a.answer);
}

function protocol(data: Record<string, unknown>): Api {
  const v = text(data, "api") || "openai";
  if (v !== "openai" && v !== "anthropic") throw new HttpError(400, `"api" must be openai or anthropic.`);
  return v;
}

function send(res: http.ServerResponse, status: number, data: unknown): void {
  res.writeHead(status, { "content-type": "application/json", "cache-control": "no-store" });
  res.end(JSON.stringify(data));
}

export function createApp(options: AppOptions): http.Server {
  const { settings } = options;
  const specs = new Specs(options.project);

  async function connected(): Promise<StoredConnection> {
    const c = await settings.connection();
    if (!c) throw new HttpError(409, "No model is connected yet.");
    return c;
  }

  /** The saved key goes only to the server it was entered for (R6). */
  async function keyFor(baseUrl: string, typed: string): Promise<string | undefined> {
    if (typed) return typed;
    const saved = await settings.connection();
    return saved?.baseUrl === baseUrl ? saved.apiKey : undefined;
  }

  /** Sends one message to the model and passes the answer on as it arrives. `finish` turns the whole text into a last event. */
  async function stream(res: http.ServerResponse, prompt: string, finish?: (text: string) => TryEvent): Promise<void> {
    const c = await connected();
    const stop = new AbortController();
    res.on("close", () => stop.abort()); // the browser left or pressed Stop
    res.writeHead(200, { "content-type": "application/x-ndjson", "cache-control": "no-store" });
    res.flushHeaders();
    const emit = (e: TryEvent) => res.write(JSON.stringify(e) + "\n");
    let whole = "";
    try {
      const stats = await chat(c, prompt, {
        signal: stop.signal,
        onText: (t) => {
          whole += t;
          emit({ type: "text", text: t });
        },
        onThinking: (t) => emit({ type: "thinking", text: t }),
      });
      if (finish) emit(finish(whole));
      emit({ type: "done", stats });
    } catch (err) {
      if (!stop.signal.aborted) emit({ type: "error", message: (err as Error).message });
    }
    res.end();
  }

  const routes: Record<string, (req: http.IncomingMessage, res: http.ServerResponse) => Promise<void>> = {
    "GET /api/state": async (_req, res) => {
      const c = await settings.connection();
      const state: AppState = {
        version: options.version,
        project: { name: basename(options.project) || options.project, path: options.project },
        connection: c && publicConnection(c),
      };
      send(res, 200, state);
    },

    "POST /api/find": async (_req, res) => {
      send(res, 200, { servers: await findServers(options.knownServers) });
    },

    "POST /api/look": async (req, res) => {
      const data = await readJson(req);
      const api = protocol(data);
      const baseUrl = normalizeBaseUrl(text(data, "address"), api);
      const apiKey = await keyFor(baseUrl, text(data, "apiKey"));
      const { models, software } = await listModels({ api, baseUrl, ...(apiKey && { apiKey }) });
      const server: FoundServer = { name: providerAt(baseUrl)?.name ?? software ?? new URL(baseUrl).host, api, baseUrl, models };
      send(res, 200, server);
    },

    "PUT /api/connection": async (req, res) => {
      const data = await readJson(req);
      const api = protocol(data);
      const baseUrl = normalizeBaseUrl(text(data, "baseUrl"), api);
      const model = text(data, "model");
      if (!model) throw new HttpError(400, "Pick a model.");
      const apiKey = await keyFor(baseUrl, text(data, "apiKey"));
      const offered = (await listModels({ api, baseUrl, ...(apiKey && { apiKey }) })).models.find((m) => m.id === model);
      if (!offered) throw new ModelError(`${new URL(baseUrl).host} no longer offers "${model}". Pick another model.`);
      const connection: StoredConnection = {
        api,
        baseUrl,
        model,
        ...(offered.contextLength !== undefined && { contextLength: offered.contextLength }),
        ...(apiKey && { apiKey }),
      };
      await settings.saveConnection(connection);
      send(res, 200, publicConnection(connection));
    },

    "GET /api/connection/status": async (_req, res) => {
      const c = await connected();
      let status: ConnectionStatus;
      try {
        const { models } = await listModels(c);
        status = models.some((m) => m.id === c.model)
          ? { ok: true }
          : { ok: false, message: `The server no longer offers "${c.model}". Pick another model.` };
      } catch (err) {
        status = { ok: false, message: (err as Error).message };
      }
      send(res, 200, status);
    },

    "POST /api/try": async (req, res) => {
      const prompt = text(await readJson(req), "prompt");
      if (!prompt) throw new HttpError(400, "Type a message first.");
      await stream(res, prompt);
    },

    "GET /api/specs": async (_req, res) => send(res, 200, { specs: await specs.list() }),

    "POST /api/specs": async (req, res) => {
      const data = await readJson(req);
      send(res, 201, await specs.create(text(data, "body"), status(data)));
    },

    "POST /api/specs/draft": async (req, res) => {
      const data = await readJson(req);
      const body = text(data, "body");
      const own = text(data, "id");
      const context = {
        readme: await specs.readme(MAX_README),
        specs: (await specs.list()).filter((s) => s.id !== own && !s.problem).map((s) => s.title),
      };
      let prompt: string;
      if (body) {
        const revision = { body, answers: answers(data), change: text(data, "change") };
        if (revision.answers.length === 0 && !revision.change) throw new HttpError(400, "Answer a question or say what to change first.");
        prompt = revisePrompt(revision, context);
      } else {
        const description = text(data, "description");
        if (!description) throw new HttpError(400, "Describe the feature first.");
        prompt = draftPrompt(description, context);
      }
      await stream(res, prompt, (answer) => {
        const spec = readAnswer(answer, body ? parseSpec(body) : undefined);
        if (spec === null) throw new ModelError("The model did not answer with a spec. Try again, or use a more capable model.");
        return { type: "spec", body: spec };
      });
    },
  };

  /** GET and PUT of one spec. */
  async function one(id: string, req: http.IncomingMessage, res: http.ServerResponse): Promise<void> {
    if (req.method === "GET") return send(res, 200, await specs.read(id));
    if (req.method !== "PUT") throw new HttpError(404, "Not found.");
    const data = await readJson(req);
    send(res, 200, await specs.update(id, text(data, "body"), status(data), text(data, "version")));
  }

  async function file(path: string, res: http.ServerResponse): Promise<void> {
    const rel = normalize(path === "/" ? "/index.html" : path);
    const full = join(options.ui, rel);
    if (!full.startsWith(options.ui + sep)) throw new HttpError(404, "Not found.");
    let body: Buffer;
    try {
      body = await readFile(full);
    } catch {
      throw new HttpError(404, rel === `${sep}index.html` ? "The UI is not built. Run npm run build." : "Not found.");
    }
    res.writeHead(200, {
      "content-type": TYPES[extname(full)] ?? "application/octet-stream",
      "cache-control": "no-cache",
      "content-security-policy": "default-src 'self'; img-src 'self' data:; frame-ancestors 'none'",
      "x-content-type-options": "nosniff",
    });
    res.end(body);
  }

  return http.createServer(async (req, res) => {
    try {
      checkCaller(req);
      const path = decodeURIComponent(new URL(req.url ?? "/", "http://localhost").pathname);
      const route = routes[`${req.method} ${path}`];
      const id = /^\/api\/specs\/([^/]+)$/.exec(path)?.[1];
      if (route) await route(req, res);
      else if (id) await one(id, req, res);
      else if (req.method === "GET" && !path.startsWith("/api/")) await file(path, res);
      else throw new HttpError(404, "Not found.");
    } catch (err) {
      if (res.headersSent) {
        res.end();
        return;
      }
      const status = err instanceof HttpError || err instanceof SpecError ? err.status : err instanceof ModelError ? 502 : err instanceof URIError ? 400 : 500;
      send(res, status, { error: (err as Error).message });
    }
  });
}
