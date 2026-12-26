import assert from "node:assert/strict";
import { execFile, spawn } from "node:child_process";
import { mkdtemp, mkdir, readFile, rm, stat, writeFile } from "node:fs/promises";
import http from "node:http";
import type { AddressInfo } from "node:net";
import { tmpdir } from "node:os";
import { basename, join } from "node:path";
import { test, type TestContext } from "node:test";
import { setTimeout as sleep } from "node:timers/promises";
import { promisify } from "node:util";
import { delta, sse, startFakeModel, type FakeOptions } from "../scripts/fake-model.ts";
import { createApp } from "../src/server/app.ts";
import { chat, findServers, listModels, normalizeBaseUrl } from "../src/server/model.ts";
import { Settings, settingsDir } from "../src/server/settings.ts";
import type { AppState, Connection, FoundServer, TryEvent } from "../src/shared/types.ts";

const CLI = join(import.meta.dirname, "..", "src", "server", "cli.ts");

async function folder(t: TestContext): Promise<string> {
  const dir = await mkdtemp(join(tmpdir(), "af-"));
  t.after(() => rm(dir, { recursive: true, force: true }));
  return dir;
}

async function fakeModel(t: TestContext, options?: FakeOptions) {
  const fake = await startFakeModel(options);
  t.after(() => fake.close());
  return fake;
}

async function app(t: TestContext, known: { name: string; baseUrl: string }[] = []) {
  const dir = await folder(t);
  const ui = join(dir, "ui");
  await mkdir(ui);
  await writeFile(join(ui, "index.html"), "<title>ui</title>");
  await writeFile(join(dir, "secret.txt"), "secret");
  const settings = new Settings(join(dir, "home"));
  const server = createApp({ project: dir, settings, version: "1.2.3", ui, knownServers: known });
  await new Promise<void>((r) => server.listen(0, "127.0.0.1", r));
  t.after(() => {
    server.close();
    server.closeAllConnections();
  });
  const { port } = server.address() as AddressInfo;
  const url = `http://127.0.0.1:${port}`;
  const call = async (method: string, path: string, body?: unknown) => {
    const res = await fetch(url + path, { method, ...(body !== undefined && { headers: { "content-type": "application/json" }, body: JSON.stringify(body) }) });
    return { status: res.status, data: (await res.json()) as any };
  };
  /** Sends a request with any header, Host included, which fetch does not allow. */
  const raw = (method: string, path: string, headers: Record<string, string>) =>
    new Promise<number>((resolve, reject) => {
      http.request({ port, host: "127.0.0.1", method, path, headers }, (res) => resolve((res.resume(), res.statusCode!))).on("error", reject).end();
    });
  return { dir, url, port, settings, call, raw };
}

async function ask(url: string, prompt: string): Promise<TryEvent[]> {
  const res = await fetch(`${url}/api/try`, { method: "POST", headers: { "content-type": "application/json" }, body: JSON.stringify({ prompt }) });
  return (await res.text()).trim().split("\n").map((l) => JSON.parse(l) as TryEvent);
}

const streamed = (...pieces: string[]): FakeOptions => ({
  answer: (_b, res) => {
    res.writeHead(200, { "content-type": "text/event-stream" });
    res.end(pieces.join(""));
  },
});

const run = (baseUrl: string, idle?: number, signal = new AbortController().signal) => {
  let text = "";
  let thinking = "";
  return chat({ baseUrl, model: "m" }, "hi", { signal, onText: (s) => (text += s), onThinking: (s) => (thinking += s) }, idle).then((stats) => ({ text, thinking, stats }));
};

test("R1 the command serves the given folder and prints its address", async (t) => {
  const dir = await folder(t);
  const child = spawn(process.execPath, [CLI, dir, "--port", "0", "--no-open"], { env: { ...process.env, AGENT_FACTORY_HOME: dir } });
  t.after(() => child.kill());
  let out = "";
  for await (const chunk of child.stdout) if (/Stop:/.test((out += chunk))) break;
  const url = /http:\/\/127\.0\.0\.1:\d+/.exec(out)?.[0];
  assert.ok(url, out);
  const state = (await (await fetch(`${url}/api/state`)).json()) as AppState;
  assert.deepEqual(state.project, { name: basename(dir), path: dir });
  assert.equal(state.connection, null);
});

test("R1 the command refuses a missing folder and a bad port", async () => {
  const cli = (...args: string[]) => promisify(execFile)(process.execPath, [CLI, ...args]).then(() => "", (e: { stderr: string }) => e.stderr);
  assert.match(await cli("/no/such/folder"), /is not a folder/);
  assert.match(await cli("--port", "abc"), /not a port number/);
  assert.match(await cli("--nope"), /Usage:/);
});

test("R2 other hosts and other sites are refused", async (t) => {
  const { port, raw } = await app(t);
  const host = `127.0.0.1:${port}`;
  assert.equal(await raw("GET", "/api/state", { host }), 200);
  assert.equal(await raw("GET", "/api/state", { host: `localhost:${port}` }), 200);
  assert.equal(await raw("GET", "/api/state", { host: `evil.example:${port}` }), 403);
  assert.equal(await raw("POST", "/api/find", { host, origin: "http://evil.example" }), 403);
  assert.equal(await raw("POST", "/api/find", { host, origin: "null" }), 403);
  assert.equal(await raw("POST", "/api/find", { host, origin: `http://${host}` }), 200);
  assert.equal(await raw("POST", "/api/try", { host, "content-type": "text/plain" }), 415);
});

test("R2 only UI files are served", async (t) => {
  const { url, port, raw } = await app(t);
  assert.match(await (await fetch(url)).text(), /ui/);
  assert.equal(await raw("GET", "/..%2fsecret.txt", { host: `127.0.0.1:${port}` }), 404);
  assert.equal(await raw("GET", "/%", { host: `127.0.0.1:${port}` }), 400);
});

test("R3 running servers are found and the others are left out", async (t) => {
  const fake = await fakeModel(t, { models: [{ id: "qwen", owned_by: "colibri", context_length: 65536 }] });
  const gone = await startFakeModel();
  await gone.close();
  const servers = await findServers([
    { name: "some server", baseUrl: fake.baseUrl },
    { name: "Ollama", baseUrl: gone.baseUrl },
  ]);
  assert.deepEqual(servers, [{ name: "colibri", baseUrl: fake.baseUrl, models: [{ id: "qwen", contextLength: 65536 }] }]);
});

test("R4 addresses are accepted the way people type them", () => {
  for (const typed of ["127.0.0.1:8000", "http://127.0.0.1:8000/", " http://127.0.0.1:8000/v1/ ", "http://127.0.0.1:8000/v1/chat/completions"]) {
    assert.equal(normalizeBaseUrl(typed), "http://127.0.0.1:8000/v1", typed);
  }
  assert.equal(normalizeBaseUrl("https://openrouter.ai/api/v1"), "https://openrouter.ai/api/v1");
  for (const bad of ["", "ftp://x", "http://user:pass@x", "http://"]) assert.throws(() => normalizeBaseUrl(bad), bad);
});

test("R4 a typed address lists its models, with a key when it needs one", async (t) => {
  const fake = await fakeModel(t, { requireKey: "k1" });
  const { call } = await app(t);
  const address = fake.baseUrl.replace("/v1", "");
  const refused = await call("POST", "/api/look", { address });
  assert.equal(refused.status, 502);
  assert.match(refused.data.error, /rejected the API key/);
  const { data } = await call("POST", "/api/look", { address, apiKey: "k1" });
  assert.equal((data as FoundServer).models[0]?.id, "practice-model");
});

test("R5 the connection is kept in a private file and used again", async (t) => {
  const fake = await fakeModel(t);
  const { dir, call, settings } = await app(t);
  const { status, data } = await call("PUT", "/api/connection", { baseUrl: fake.baseUrl, model: "practice-model", apiKey: "k1" });
  assert.equal(status, 200);
  assert.deepEqual(data as Connection, { baseUrl: fake.baseUrl, model: "practice-model", contextLength: 32768, hasKey: true });
  if (process.platform !== "win32") assert.equal((await stat(settings.path)).mode & 0o777, 0o600);
  assert.deepEqual(await new Settings(join(dir, "home")).connection(), { baseUrl: fake.baseUrl, model: "practice-model", contextLength: 32768, apiKey: "k1" });
  assert.equal(settingsDir({ AGENT_FACTORY_HOME: "/x" }), "/x");
});

test("R5 a model the server does not offer is not saved", async (t) => {
  const fake = await fakeModel(t);
  const { call, settings } = await app(t);
  assert.match((await call("PUT", "/api/connection", { baseUrl: fake.baseUrl, model: "other" })).data.error, /no longer offers/);
  assert.equal(await settings.connection(), null);
});

test("R5 a damaged settings file is reported, not replaced", async (t) => {
  const { dir, call, settings } = await app(t);
  await mkdir(join(dir, "home"));
  await writeFile(settings.path, "{oops");
  const { status, data } = await call("GET", "/api/state");
  assert.equal(status, 500);
  assert.match(data.error, /settings\.json is not valid JSON/);
  assert.equal(await readFile(settings.path, "utf8"), "{oops");
});

test("R6 the key stays on this side and with its own server", async (t) => {
  const first = await fakeModel(t, { requireKey: "k1" });
  const second = await fakeModel(t);
  const { call, settings } = await app(t);
  await call("PUT", "/api/connection", { baseUrl: first.baseUrl, model: "practice-model", apiKey: "k1" });
  assert.doesNotMatch(JSON.stringify((await call("GET", "/api/state")).data), /k1/);
  // the same server again, no key typed: the saved one is used
  assert.equal((await call("PUT", "/api/connection", { baseUrl: first.baseUrl, model: "practice-model" })).status, 200);
  assert.equal((await settings.connection())?.apiKey, "k1");
  // another server never sees it
  await call("POST", "/api/look", { address: second.baseUrl });
  await call("PUT", "/api/connection", { baseUrl: second.baseUrl, model: "practice-model" });
  assert.ok(second.keys.length > 0 && second.keys.every((k) => k === undefined));
  assert.equal((await settings.connection())?.apiKey, undefined);
});

test("R7 R9 the answer streams, with reasoning apart and figures at the end", async (t) => {
  const fake = await fakeModel(t);
  const { url, call } = await app(t);
  await call("PUT", "/api/connection", { baseUrl: fake.baseUrl, model: "practice-model" });
  const events = await ask(url, "hello");
  const join_ = (type: string) => events.filter((e) => e.type === type).map((e) => (e as { text: string }).text).join("");
  assert.match(join_("text"), /^The connection works\./);
  assert.match(join_("thinking"), /^The user wants/);
  const last = events.at(-1)!;
  assert.equal(last.type, "done");
  assert.ok(last.type === "done" && last.stats.promptTokens === 12 && last.stats.answerTokens === 58 && last.stats.seconds >= last.stats.firstTokenSeconds!);
  assert.deepEqual(fake.requests[0]?.messages, [{ role: "user", content: "hello" }]);
});

test("R7 text split inside a character arrives whole", async (t) => {
  const bytes = Buffer.from(delta({ content: "é✓" }, "stop"));
  const cut = bytes.indexOf(0xc3) + 1;
  const fake = await fakeModel(t, {
    answer: async (_b, res) => {
      res.writeHead(200);
      res.write(bytes.subarray(0, cut));
      await sleep(30);
      res.end(bytes.subarray(cut));
    },
  });
  assert.equal((await run(fake.baseUrl)).text, "é✓");
});

test("R8 leaving the page stops the model server too", async (t) => {
  const fake = await fakeModel(t, { delay: 50 });
  const { url, call } = await app(t);
  await call("PUT", "/api/connection", { baseUrl: fake.baseUrl, model: "practice-model" });
  const stop = new AbortController();
  const res = await fetch(`${url}/api/try`, { method: "POST", headers: { "content-type": "application/json" }, body: '{"prompt":"hi"}', signal: stop.signal });
  await res.body!.getReader().read();
  stop.abort();
  for (let i = 0; i < 40 && fake.aborted === 0; i++) await sleep(25);
  assert.equal(fake.aborted, 1);
});

test("R10 keepalives hold a slow answer open and silence ends it", async (t) => {
  const slow = await fakeModel(t, {
    answer: async (_b, res) => {
      res.writeHead(200);
      for (let i = 0; i < 6; i++) {
        res.write(i % 2 ? ": keepalive\n\n" : delta({ reasoning_content: "" }));
        await sleep(100);
      }
      res.end(delta({ content: "ok" }, "stop"));
    },
  });
  assert.equal((await run(slow.baseUrl, 300)).text, "ok");
  const silent = await fakeModel(t, { answer: () => {} });
  await assert.rejects(run(silent.baseUrl, 100), /sent nothing for/);
  const stalled = await fakeModel(t, { answer: (_b, res) => void res.writeHead(200).write(delta({ content: "a" })) });
  await assert.rejects(run(stalled.baseUrl, 100), /sent nothing for/);
});

test("R11 failures say what happened and what to do", async (t) => {
  const gone = await startFakeModel();
  await gone.close();
  await assert.rejects(run(gone.baseUrl), /Nothing is listening at .*Start the model server/);

  const status = (code: number, error: unknown): FakeOptions => ({
    answer: (_b, res) => void res.writeHead(code).end(JSON.stringify({ error })),
  });
  const cases: [FakeOptions, RegExp][] = [
    [status(401, { message: "no" }), /rejected the API key/],
    [status(404, { message: "no" }), /no model named "m"/],
    [status(400, { message: "9000 tokens", code: "context_length_exceeded" }), /too long for this model/],
    [status(429, "busy"), /busy or over its limit/],
    [status(503, { message: "" }), /still loading/],
    [status(500, "boom"), /HTTP 500\): boom/],
    [streamed(delta({ content: "a" }, "length"), sse("[DONE]")), /cut off/],
    [streamed(delta({ content: "a" })), /stopped before it was finished/],
    [streamed(sse({ error: { message: "out of memory" } })), /out of memory/],
    [streamed("data: {oops\n\n"), /could not be read/],
  ];
  for (const [options, expected] of cases) {
    const fake = await fakeModel(t, options);
    await assert.rejects(run(fake.baseUrl), expected);
  }
  const page = http.createServer((_q, r) => r.end("<html>")).listen(0, "127.0.0.1");
  t.after(() => page.close());
  await new Promise((r) => page.once("listening", r));
  await assert.rejects(listModels(`http://127.0.0.1:${(page.address() as AddressInfo).port}/v1`), /not like a model server/);
});

test("R11 a failure during an answer reaches the screen", async (t) => {
  const fake = await fakeModel(t, streamed(delta({ content: "half" })));
  const { url, call } = await app(t);
  await call("PUT", "/api/connection", { baseUrl: fake.baseUrl, model: "practice-model" });
  const events = await ask(url, "hi");
  assert.deepEqual(events.map((e) => e.type), ["text", "error"]);
});

test("R12 the state is checked without running the model", async (t) => {
  const fake = await startFakeModel();
  const { call } = await app(t);
  assert.equal((await call("GET", "/api/connection/status")).status, 409);
  await call("PUT", "/api/connection", { baseUrl: fake.baseUrl, model: "practice-model" });
  assert.deepEqual((await call("GET", "/api/connection/status")).data, { ok: true });
  assert.equal(fake.requests.length, 0);
  await fake.close();
  const { data } = await call("GET", "/api/connection/status");
  assert.equal(data.ok, false);
  assert.match(data.message, /Nothing is listening/);
});
