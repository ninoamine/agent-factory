import { readFile } from "node:fs/promises";
import http from "node:http";
import { basename, dirname, extname, join, normalize, sep } from "node:path";
import { type Api, providerAt } from "../shared/providers.ts";
import { readQuestions } from "../shared/guide.ts";
import { excerpt } from "../shared/output.ts";
import { parseSpec, readAnswer, type SpecStatus } from "../shared/spec.ts";
import { parseTasks, readTasks } from "../shared/tasks.ts";
import { type AnswerStats, type AppState, backupOf, type CheckEvent, type ConnectionStatus, type FileChange, type FoundServer, type Models, type Role, roleOf, sameModel, type Slot, SLOTS, type SpecFile, type TryEvent, type VerifyState } from "../shared/types.ts";
import { build } from "./build.ts";
import { Checks } from "./checks.ts";
import { ModelError, UserError } from "./errors.ts";
import { ProjectFiles, safePath } from "./files.ts";
import { Git, messagesIn } from "./git.ts";
import { chat, findServers, KNOWN_SERVERS, listModels, normalizeBaseUrl } from "./model.ts";
import { draftPrompt, questionsPrompt, revisePrompt, tasksPrompt } from "./prompts.ts";
import { publicConnection, type Settings, type StoredConnection } from "./settings.ts";
import { Specs } from "./specs.ts";
import { Undo } from "./undo.ts";
import { fingerprintOf, verify } from "./verify.ts";

export interface AppOptions {
  project: string;
  settings: Settings;
  version: string;
  /** Folder of the built UI. */
  ui: string;
  knownServers?: typeof KNOWN_SERVERS;
}

const MAX_REQUEST = 10 << 20; // a proposal holds whole files
/** Characters in a token, at the low end for code. */
const CHARS = 3;
/** Tokens a model is taken to have when its server does not say. */
const USUAL_CONTEXT = 32_768;
const MAX_FILES_TEXT = 300_000;
/** Characters of a failed check for the model. The browser sends less, unless the person adds to it. */
const MAX_FAILURE = 16_000;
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

function changes(data: Record<string, unknown>): FileChange[] {
  if (data.changes === undefined) return [];
  if (!Array.isArray(data.changes)) throw new HttpError(400, `"changes" must be a list.`);
  return data.changes.map((c: Partial<FileChange> | null) => {
    const ok = (v: unknown): v is string | null => v === null || typeof v === "string";
    if (typeof c?.path !== "string" || !ok(c.before) || !ok(c.after)) throw new HttpError(400, "A change needs a path, a before and an after.");
    return { path: safePath(c.path), before: c.before, after: c.after };
  });
}

function protocol(data: Record<string, unknown>): Api {
  const v = text(data, "api") || "openai";
  if (v !== "openai" && v !== "anthropic") throw new HttpError(400, `"api" must be openai or anthropic.`);
  return v;
}

function slotNamed(name: string): Slot {
  const slot = SLOTS.find((s) => s === name);
  if (!slot) throw new HttpError(400, `There is no model "${name}". Use one of ${SLOTS.join(", ")}.`);
  return slot;
}

function send(res: http.ServerResponse, status: number, data: unknown): void {
  res.writeHead(status, { "content-type": "application/json", "cache-control": "no-store" });
  res.end(JSON.stringify(data));
}

export interface App extends http.Server {
  /** Settles when the project's commands have ended. They are stopped when their page closes. */
  checksEnded(): Promise<void>;
}

export function createApp(options: AppOptions): App {
  const { settings } = options;
  const specs = new Specs(options.project);
  const files = new ProjectFiles(options.project);
  const checks = new Checks(options.project);
  const git = new Git(options.project);
  const undo = new Undo(dirname(settings.path), files);

  /** The model for this work, and then its backup. Without a coding model, the thinking model does it all (R16, R19). */
  async function connected(role: Role): Promise<[StoredConnection, StoredConnection?]> {
    const used = role === "coding" && (await settings.connection("coding")) ? "coding" : "thinking";
    const c = await settings.connection(used);
    if (!c) throw new HttpError(409, "No model is connected yet.");
    const backup = await settings.connection(backupOf(used));
    return backup && !sameModel(c, backup) ? [c, backup] : [c];
  }

  async function modelIn(slot: Slot): Promise<StoredConnection> {
    const c = await settings.connection(slot);
    if (!c) throw new HttpError(409, "No model is connected yet.");
    return c;
  }

  /** A saved key goes only to the server it was entered for (R6). Every model there can use it, and the one being changed keeps its own. */
  async function keyFor(baseUrl: string, typed: string, slot: Slot): Promise<string | undefined> {
    if (typed) return typed;
    const saved = await Promise.all([slot, ...SLOTS].map((s) => settings.connection(s)));
    return saved.find((c) => c?.baseUrl === baseUrl && c.apiKey)?.apiKey;
  }

  async function connect(req: http.IncomingMessage, res: http.ServerResponse, slot: Slot): Promise<void> {
    const data = await readJson(req);
    const api = protocol(data);
    const baseUrl = normalizeBaseUrl(text(data, "baseUrl"), api);
    const model = text(data, "model");
    if (!model) throw new HttpError(400, "Pick a model.");
    if (slot !== "thinking") {
      const first = await modelIn(slot === "codingBackup" ? "coding" : "thinking");
      if (slot !== "coding" && sameModel(first, { baseUrl, model })) throw new HttpError(400, `"${model}" is the model this one has to replace when it fails. Pick another model.`);
    }
    const apiKey = await keyFor(baseUrl, text(data, "apiKey"), slot);
    const offered = (await listModels({ api, baseUrl, ...(apiKey && { apiKey }) })).models.find((m) => m.id === model);
    if (!offered) throw new ModelError(`${new URL(baseUrl).host} no longer offers "${model}". Pick another model.`);
    const connection: StoredConnection = {
      api,
      baseUrl,
      model,
      ...(offered.contextLength !== undefined && { contextLength: offered.contextLength }),
      ...(apiKey && { apiKey }),
    };
    await settings.saveConnection(connection, slot);
    send(res, 200, publicConnection(connection));
  }

  async function reachable(res: http.ServerResponse, slot: Slot): Promise<void> {
    const c = await modelIn(slot);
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
  }

  type Emit = (e: TryEvent) => void;
  /** Sends one message to the model, passes the answer on as it arrives, and returns it: all of it, or about the first `limit` characters. */
  type Ask = (prompt: string, limit?: number) => Promise<string>;

  /** Does one piece of work with the model, and once more from its start with the backup when the model fails (R19). */
  type Attempt = <T>(work: (ask: Ask, c: StoredConnection, last: boolean) => Promise<T>) => Promise<T>;

  /** Answers with events. The model stops when the browser leaves or Stop is pressed. */
  async function stream(res: http.ServerResponse, [first, backup]: [StoredConnection, StoredConnection?], work: (attempt: Attempt, emit: Emit) => Promise<void>): Promise<void> {
    let c = first;
    const stop = new AbortController();
    res.on("close", () => stop.abort());
    res.writeHead(200, { "content-type": "application/x-ndjson", "cache-control": "no-store" });
    res.flushHeaders();
    const emit: Emit = (e) => void res.write(JSON.stringify(e) + "\n");
    let stats: AnswerStats = { seconds: 0 };
    const ask: Ask = async (prompt, limit = Infinity) => {
      let whole = "";
      const enough = new AbortController();
      const said = () => whole.replace(/^[\s\S]*<\/think>/, ""); // some servers leave the reasoning in the text
      try {
        stats = await chat(c, prompt, {
          signal: AbortSignal.any([stop.signal, enough.signal]),
          onText: (t) => {
            whole += t;
            emit({ type: "text", text: t });
            if (whole.length > limit && !/^\s*<think>/.test(said()) && said().length > limit) enough.abort();
          },
          onThinking: (t) => emit({ type: "thinking", text: t }),
        });
      } catch (err) {
        if (!enough.signal.aborted || stop.signal.aborted) throw err;
      }
      return said();
    };
    let failure = "";
    const attempt: Attempt = async (part) => {
      try {
        return await part(ask, c, !backup || c === backup);
      } catch (err) {
        if (stop.signal.aborted || !(err instanceof ModelError) || !backup) throw err;
        if (c === backup) throw new ModelError(`${first.model} failed: ${failure} Its backup ${backup.model} failed too: ${err.message}`);
        failure = err.message;
        c = backup; // for the rest of this request
        emit({ type: "backup", from: first.model, to: backup.model, reason: failure });
        return attempt(part);
      }
    };
    try {
      await work(attempt, emit);
      emit({ type: "done", stats });
    } catch (err) {
      if (!stop.signal.aborted) emit({ type: "error", message: (err as Error).message });
    }
    res.end();
  }

  /** Characters of the project's files in one message: half of the context. The rest is for the spec, the reasoning and the answer. */
  const budgetFor = (c: StoredConnection): number => Math.floor(Math.min(MAX_FILES_TEXT, ((c.contextLength ?? USUAL_CONTEXT) * CHARS) / 2));

  /** What the model is told about the project to write a spec (R4 of write-spec). */
  const contextFor = async (own: string) => ({
    readme: await specs.readme(MAX_README),
    specs: (await specs.list()).filter((s) => s.id !== own && !s.problem).map((s) => s.title),
  });

  /** Only an approved spec is split and built (R1 of build-tasks). */
  function approved(spec: SpecFile): void {
    if (spec.status === "draft") throw new HttpError(409, "Approve the spec first.");
  }

  const routes: Record<string, (req: http.IncomingMessage, res: http.ServerResponse) => Promise<void>> = {
    "GET /api/state": async (_req, res) => {
      const saved = await Promise.all(SLOTS.map(async (s) => [s, await settings.connection(s)] as const));
      const state: AppState = {
        version: options.version,
        project: { name: basename(options.project) || options.project, path: options.project },
        models: Object.fromEntries(saved.map(([s, c]) => [s, c && publicConnection(c)])) as Models,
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
      const apiKey = await keyFor(baseUrl, text(data, "apiKey"), slotNamed(text(data, "slot") || "thinking"));
      const { models, software } = await listModels({ api, baseUrl, ...(apiKey && { apiKey }) });
      const server: FoundServer = { name: providerAt(baseUrl)?.name ?? software ?? new URL(baseUrl).host, api, baseUrl, models };
      send(res, 200, server);
    },

    "POST /api/try": async (req, res) => {
      const data = await readJson(req);
      const prompt = text(data, "prompt");
      if (!prompt) throw new HttpError(400, "Type a message first.");
      // The model being tried answers for itself, without its backup.
      await stream(res, [await modelIn(slotNamed(text(data, "slot") || "thinking"))], (attempt) => attempt(async (ask) => void (await ask(prompt))));
    },

    "GET /api/checks": async (_req, res) => send(res, 200, { commands: await settings.checks(options.project) }),

    "POST /api/checks/run": async (req, res) => {
      const commands = text(await readJson(req), "commands").split("\n").map((l) => l.trim()).filter(Boolean);
      if (commands.length === 0) throw new HttpError(400, "Type a command first.");
      checks.free();
      await settings.saveChecks(options.project, commands.join("\n"));
      const stop = new AbortController();
      res.on("close", () => stop.abort());
      if (res.destroyed) return;
      res.writeHead(200, { "content-type": "application/x-ndjson", "cache-control": "no-store" });
      /** Returns a promise when the browser cannot keep up, for the command to wait. */
      const emit = (e: CheckEvent) => {
        if (res.write(JSON.stringify(e) + "\n") || res.destroyed) return;
        return new Promise<void>((r) => void res.once("drain", r).once("close", r));
      };
      const place = await git.place();
      await checks.run(commands, stop.signal, emit).catch((err: Error) => emit({ type: "error", message: err.message }));
      await git.madeSince(place, messagesIn(commands.join("\n"))).then((made) => settings.addTemporary(options.project, made)).catch(() => {}); // then they are ordinary commits
      res.end();
    },

    "GET /api/changes": async (_req, res) => send(res, 200, await git.changes(await settings.temporary(options.project))),

    "POST /api/commit": async (req, res) => {
      const data = await readJson(req);
      const { paths } = data;
      if (!Array.isArray(paths) || !paths.every((p) => typeof p === "string")) throw new HttpError(400, `"paths" must be a list of files.`);
      send(res, 200, { commit: await git.commit(text(data, "message"), paths, text(data, "version"), await settings.temporary(options.project)) });
    },

    "GET /api/specs": async (_req, res) => send(res, 200, { specs: await specs.list() }),

    "POST /api/specs": async (req, res) => {
      const data = await readJson(req);
      send(res, 201, await specs.create(text(data, "body"), status(data)));
    },

    "POST /api/specs/questions": async (req, res) => {
      const idea = text(await readJson(req), "idea");
      if (!idea) throw new HttpError(400, "Type your idea first.");
      const prompt = questionsPrompt(idea, await contextFor(""));
      await stream(res, await connected("thinking"), (attempt, emit) => attempt(async (ask) => {
        const questions = readQuestions(await ask(prompt));
        if (questions.length === 0) throw new ModelError("The model did not answer with questions. Try again, or use the standard questions.");
        emit({ type: "questions", questions });
      }));
    },

    "POST /api/specs/draft": async (req, res) => {
      const data = await readJson(req);
      const body = text(data, "body");
      const context = await contextFor(text(data, "id"));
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
      await stream(res, await connected("thinking"), (attempt, emit) => attempt(async (ask) => {
        const spec = readAnswer(await ask(prompt), body ? parseSpec(body) : undefined);
        if (spec === null) throw new ModelError("The model did not answer with a spec. Try again, or use a more capable model.");
        emit({ type: "document", body: spec });
      }));
    },
  };

  /** The routes with a name in them. In those of a spec, the first group is its id and the second a task number. */
  const namedRoutes: [method: string, path: RegExp, run: (req: http.IncomingMessage, res: http.ServerResponse, id: string, task: number) => Promise<void>][] = [
    ["PUT", /^\/api\/models\/([^/]+)$/, (req, res, name) => connect(req, res, slotNamed(name))],

    ["GET", /^\/api\/models\/([^/]+)\/status$/, (_req, res, name) => reachable(res, slotNamed(name))],

    ["DELETE", /^\/api\/models\/([^/]+)$/, async (_req, res, name) => {
      const slot = slotNamed(name);
      if (slot === "thinking") throw new HttpError(400, "The thinking model can be changed, not removed.");
      await settings.forget(slot);
      send(res, 200, {});
    }],

    ["GET", /^\/api\/specs\/([^/]+)$/, async (_req, res, id) => send(res, 200, await specs.read(id))],

    ["PUT", /^\/api\/specs\/([^/]+)$/, async (req, res, id) => {
      const data = await readJson(req);
      send(res, 200, await specs.update(id, text(data, "body"), status(data), text(data, "version")));
    }],

    // The verdicts are in the browser, so it says whether every requirement is met.
    ["POST", /^\/api\/specs\/([^/]+)\/settle$/, async (req, res, id) => {
      const { met } = await readJson(req);
      if (typeof met !== "boolean") throw new HttpError(400, `"met" must be true or false.`);
      send(res, 200, await specs.settle(id, met));
    }],

    ["GET", /^\/api\/specs\/([^/]+)\/tasks$/, async (_req, res, id) => send(res, 200, await specs.tasks(id))],

    ["PUT", /^\/api\/specs\/([^/]+)\/tasks$/, async (req, res, id) => {
      const data = await readJson(req);
      send(res, 200, await specs.saveTasks(id, text(data, "body"), text(data, "version") || null));
    }],

    ["POST", /^\/api\/specs\/([^/]+)\/tasks\/draft$/, async (req, res, id) => {
      const data = await readJson(req);
      const body = text(data, "body");
      const spec = await specs.read(id);
      approved(spec);
      const prompt = tasksPrompt(spec.body, (await files.list()).slice(0, 500), body ? { body, change: text(data, "change") } : undefined);
      await stream(res, await connected("thinking"), (attempt, emit) => attempt(async (ask) => {
        const tasks = readTasks(await ask(prompt), parseSpec(spec.body), parseTasks(body));
        if (tasks === null) throw new ModelError("The model did not answer with a list of tasks. Try again, or use a more capable model.");
        emit({ type: "document", body: tasks });
      }));
    }],

    ["POST", /^\/api\/specs\/([^/]+)\/tasks\/(\d+)\/build$/, async (req, res, id, number) => {
      const data = await readJson(req);
      const previous = changes(data);
      const note = text(data, "note");
      const failure = excerpt(text(data, "failure"), MAX_FAILURE);
      const { spec, body } = await specs.tasks(id);
      approved(spec);
      const task = parseTasks(body ?? "").find((t) => t.number === number);
      if (!task) throw new HttpError(404, `There is no saved task T${number}.`);
      if ((task.done || previous.length > 0) && !note && !failure) throw new HttpError(400, "Say what is wrong or missing first.");
      await stream(res, await connected("coding"), (attempt, emit) => attempt(async (ask, c) => {
        const request = { spec: spec.body, tasks: body!, task: `T${number} ${task.title}`, done: task.done, note, failure, checks: await settings.checks(options.project), started: previous.length > 0, previous };
        const result = await build(files, request, budgetFor(c), {
          ask,
          onRead: (names) => emit({ type: "read", files: names }),
          onRetry: (reason) => emit({ type: "retry", reason }),
        });
        emit("advice" in result ? { type: "advice", text: result.advice } : { type: "changes", changes: result });
      }));
    }],

    ["POST", /^\/api\/specs\/([^/]+)\/tasks\/(\d+)\/accept$/, async (req, res, id, number) => {
      const accepted = changes(await readJson(req));
      if (accepted.length === 0) throw new HttpError(400, "There is nothing to write.");
      const { body } = await specs.tasks(id);
      const task = parseTasks(body ?? "").find((t) => t.number === number);
      if (!task) throw new HttpError(404, `There is no saved task T${number}.`);
      await undo.keep(id, number, accepted, !task.done, () => files.apply(accepted));
      send(res, 200, await specs.markTask(id, number, true));
    }],

    ["GET", /^\/api\/specs\/([^/]+)\/tasks\/(\d+)\/files$/, async (_req, res, id, number) => {
      await specs.read(id); // refuses a name that is not a spec
      send(res, 200, { paths: await undo.paths(id, number) });
    }],

    ["GET", /^\/api\/specs\/([^/]+)\/tasks\/(\d+)\/undo$/, async (_req, res, id, number) => {
      await specs.read(id);
      send(res, 200, { changes: await undo.changes(id, number) });
    }],

    ["POST", /^\/api\/specs\/([^/]+)\/tasks\/(\d+)\/undo$/, async (req, res, id, number) => {
      const shown = changes(await readJson(req));
      await specs.read(id);
      if (JSON.stringify(await undo.changes(id, number)) !== JSON.stringify(shown)) throw new HttpError(409, "A file changed since you were shown this. Nothing was written. Undo the task again to see it.");
      await files.apply(shown);
      const state = await specs.markTask(id, number, false);
      await undo.forget(id, number);
      send(res, 200, state);
    }],

    ["GET", /^\/api\/specs\/([^/]+)\/verify$/, async (_req, res, id) => {
      send(res, 200, { ...(await specs.tasks(id)), code: fingerprintOf(await files.texts()) } satisfies VerifyState);
    }],

    ["POST", /^\/api\/specs\/([^/]+)\/verify$/, async (req, res, id) => {
      const { numbers } = await readJson(req);
      const spec = await specs.read(id);
      approved(spec);
      const wanted = parseSpec(spec.body).requirements.filter((r) => r.number !== undefined && Array.isArray(numbers) && numbers.includes(r.number));
      if (wanted.length === 0) throw new HttpError(400, "Choose a requirement of this spec first.");
      await stream(res, await connected("thinking"), async (attempt, emit) => {
        const texts = await files.texts();
        for (const r of wanted) {
          emit({ type: "verifying", number: r.number! });
          const verdict = await attempt((ask, c, last) => verify(texts, spec.body, r, budgetFor(c), { ask, strict: !last, onRead: (names) => emit({ type: "read", files: names }) }));
          emit({ type: "verdict", verdict });
        }
      });
    }],
  ];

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

  const server = http.createServer(async (req, res) => {
    try {
      checkCaller(req);
      const path = decodeURIComponent(new URL(req.url ?? "/", "http://localhost").pathname);
      const route = routes[`${req.method} ${path}`];
      const found = namedRoutes.find(([method, pattern]) => method === req.method && pattern.test(path));
      if (route) await route(req, res);
      else if (found) {
        const [, id, task] = found[1].exec(path)!;
        await found[2](req, res, id!, Number(task));
      }
      else if (req.method === "GET" && !path.startsWith("/api/")) await file(path, res);
      else throw new HttpError(404, "Not found.");
    } catch (err) {
      if (res.headersSent) {
        res.end();
        return;
      }
      const status = err instanceof HttpError || err instanceof UserError ? err.status : err instanceof ModelError ? 502 : err instanceof URIError ? 400 : 500;
      send(res, status, { error: (err as Error).message });
    }
  });
  return Object.assign(server, { checksEnded: () => checks.ended() });
}
