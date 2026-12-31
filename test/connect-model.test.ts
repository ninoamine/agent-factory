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
import type { Api } from "../src/shared/providers.ts";
import { PROVIDERS } from "../src/shared/providers.ts";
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

const run = (baseUrl: string, idle?: number, api: Api = "openai", signal = new AbortController().signal) => {
  let text = "";
  let thinking = "";
  return chat({ api, baseUrl, model: "m" }, "hi", { signal, onText: (s) => (text += s), onThinking: (s) => (thinking += s) }, idle).then((stats) => ({ text, thinking, stats }));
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
  assert.equal(state.models.thinking, null);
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
  assert.deepEqual(servers, [{ name: "colibri", api: "openai", baseUrl: fake.baseUrl, models: [{ id: "qwen", contextLength: 65536 }] }]);
});

test("R4 addresses are accepted the way people type them", () => {
  for (const typed of ["127.0.0.1:8000", "http://127.0.0.1:8000/", " http://127.0.0.1:8000/v1/ ", "http://127.0.0.1:8000/v1/chat/completions"]) {
    assert.equal(normalizeBaseUrl(typed), "http://127.0.0.1:8000/v1", typed);
  }
  assert.equal(normalizeBaseUrl("models.example.com"), "https://models.example.com/v1");
  assert.equal(normalizeBaseUrl("192.168.1.5:8000"), "http://192.168.1.5:8000/v1");
  assert.equal(normalizeBaseUrl("gateway.example.com/v1/messages", "anthropic"), "https://gateway.example.com");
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
  const { status, data } = await call("PUT", "/api/models/thinking", { baseUrl: fake.baseUrl, model: "practice-model", apiKey: "k1" });
  assert.equal(status, 200);
  assert.deepEqual(data as Connection, { api: "openai", baseUrl: fake.baseUrl, model: "practice-model", contextLength: 32768, hasKey: true });
  if (process.platform !== "win32") assert.equal((await stat(settings.path)).mode & 0o777, 0o600);
  assert.deepEqual(await new Settings(join(dir, "home")).connection(), { api: "openai", baseUrl: fake.baseUrl, model: "practice-model", contextLength: 32768, apiKey: "k1" });
  assert.equal(settingsDir({ AGENT_FACTORY_HOME: "/x" }), "/x");
});

test("R5 a model the server does not offer is not saved", async (t) => {
  const fake = await fakeModel(t);
  const { call, settings } = await app(t);
  assert.match((await call("PUT", "/api/models/thinking", { baseUrl: fake.baseUrl, model: "other" })).data.error, /no longer offers/);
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
  await call("PUT", "/api/models/thinking", { baseUrl: first.baseUrl, model: "practice-model", apiKey: "k1" });
  assert.doesNotMatch(JSON.stringify((await call("GET", "/api/state")).data), /k1/);
  // the same server again, no key typed: the saved one is used
  assert.equal((await call("PUT", "/api/models/thinking", { baseUrl: first.baseUrl, model: "practice-model" })).status, 200);
  assert.equal((await settings.connection())?.apiKey, "k1");
  // another server never sees it
  await call("POST", "/api/look", { address: second.baseUrl });
  await call("PUT", "/api/models/thinking", { baseUrl: second.baseUrl, model: "practice-model" });
  assert.ok(second.keys.length > 0 && second.keys.every((k) => k === undefined));
  assert.equal((await settings.connection())?.apiKey, undefined);
});

test("R16 a coding model builds the tasks and the thinking model does the rest", async (t) => {
  const said = (content: string): FakeOptions => ({ answer: (_b, res) => void res.writeHead(200).end(delta({ content }, "stop")) });
  const thinking = await fakeModel(t, said("Verdict: cannot tell\nWhy: No."));
  const coding = await fakeModel(t, said('<file path="n.py">\nx = 1\n</file>'));
  const { dir, call, url, settings } = await app(t);
  await mkdir(join(dir, "specs", "lend"), { recursive: true });
  await writeFile(join(dir, "specs", "lend", "spec.md"), "---\nid: lend\nstatus: approved\n---\n# Lend\n\n## Requirements\n\n- R1 Lend.\n");
  await writeFile(join(dir, "specs", "lend", "tasks.md"), "# Tasks\n\n## T1 Lend\n\n- Covers: R1\n- State: to do\n\nx\n");
  const post = async (path: string, body: unknown) => (await fetch(url + path, { method: "POST", headers: { "content-type": "application/json" }, body: JSON.stringify(body) })).text();
  const steps = async () => {
    const before = [thinking.requests.length, coding.requests.length];
    const used = async (path: string, body: unknown) => {
      await post(path, body);
      const now = [thinking.requests.length, coding.requests.length];
      const by = now[0]! > before[0]! ? (now[1]! > before[1]! ? "both" : "thinking") : now[1]! > before[1]! ? "coding" : "none";
      before.splice(0, 2, ...now);
      return by;
    };
    return [
      await used("/api/specs/draft", { description: "Lend" }),
      await used("/api/specs/lend/tasks/draft", {}),
      await used("/api/specs/lend/tasks/1/build", {}),
      await used("/api/specs/lend/verify", { numbers: [1] }),
      await used("/api/try", { prompt: "hi" }),
      await used("/api/try", { prompt: "hi", slot: "coding" }),
    ];
  };
  const of = (fake: { baseUrl: string }) => ({ baseUrl: fake.baseUrl, model: "practice-model" });

  assert.equal((await call("PUT", "/api/models/coding", of(coding))).status, 409, "the thinking model comes first");
  await call("PUT", "/api/models/thinking", of(thinking));
  assert.equal((await call("GET", "/api/state")).data.models.coding, null);
  assert.deepEqual(await steps(), ["thinking", "thinking", "thinking", "thinking", "thinking", "none"]);

  assert.equal((await call("PUT", "/api/models/coding", of(coding))).status, 200);
  const state = (await call("GET", "/api/state")).data as AppState;
  assert.deepEqual([state.models.thinking?.baseUrl, state.models.coding?.baseUrl], [thinking.baseUrl, coding.baseUrl]);
  assert.deepEqual(await steps(), ["thinking", "thinking", "coding", "thinking", "thinking", "coding"]);

  // R17: changing or losing one leaves the other
  await call("PUT", "/api/models/thinking", of(thinking));
  assert.equal((await settings.connection("coding"))?.baseUrl, coding.baseUrl);
  await coding.close();
  assert.equal((await call("GET", "/api/models/thinking/status")).data.ok, true);
  assert.equal((await call("GET", "/api/models/coding/status")).data.ok, false);
  assert.equal((await call("DELETE", "/api/models/coding")).status, 200);
  assert.equal(await settings.connection("coding"), null);
  assert.equal((await settings.connection())?.baseUrl, thinking.baseUrl);
  assert.equal((await steps())[2], "thinking");
});

test("R6 R17 both models can use a key, only at its own server", async (t) => {
  const first = await fakeModel(t, { requireKey: "k1" });
  const second = await fakeModel(t);
  const { call, settings } = await app(t);
  await call("PUT", "/api/models/thinking", { baseUrl: first.baseUrl, model: "practice-model", apiKey: "k1" });
  assert.equal((await call("POST", "/api/look", { address: first.baseUrl, slot: "coding" })).status, 200);
  assert.equal((await call("PUT", "/api/models/coding", { baseUrl: first.baseUrl, model: "practice-model" })).status, 200);
  assert.equal((await settings.connection("coding"))?.apiKey, "k1");
  assert.doesNotMatch(JSON.stringify((await call("GET", "/api/state")).data), /k1/);
  await call("PUT", "/api/models/coding", { baseUrl: second.baseUrl, model: "practice-model" });
  assert.ok(second.keys.length > 0 && second.keys.every((k) => k === undefined));
  assert.equal((await settings.connection("coding"))?.apiKey, undefined);
});

test("R19 R20 the backup takes over when a model fails, and only then", async (t) => {
  const spec = "# Lend\n\n## Goal\n\nLend.\n\n## Requirements\n\n- R1 Lend.\n- R2 Return.\n";
  let first = "";
  const reply = (content: string) => delta({ content }, "stop");
  const main = await fakeModel(t, { answer: (_b, res) => void (first === "500" ? res.writeHead(500).end("broken") : res.writeHead(200).end(reply(first))) });
  let second = "";
  const spare = await fakeModel(t, { models: [{ id: "spare", context_length: 32768 }], answer: (_b, res) => void (second === "500" ? res.writeHead(500).end("also broken") : res.writeHead(200).end(reply(second))) });
  const { dir, call, url, settings } = await app(t);
  await mkdir(join(dir, "specs", "lend"), { recursive: true });
  await writeFile(join(dir, "specs", "lend", "spec.md"), `---\nid: lend\nstatus: approved\n---\n${spec}`);
  await writeFile(join(dir, "specs", "lend", "tasks.md"), "# Tasks\n\n## T1 Lend\n\n- Covers: R1, R2\n- State: to do\n\nx\n");
  const post = async (path: string, body: unknown) => {
    const from = [main.requests.length, spare.requests.length];
    const res = await fetch(url + path, { method: "POST", headers: { "content-type": "application/json" }, body: JSON.stringify(body) });
    const events = (await res.text()).trim().split("\n").map((l) => JSON.parse(l) as TryEvent);
    const of = <T extends TryEvent["type"]>(type: T) => events.filter((e): e is Extract<TryEvent, { type: T }> => e.type === type);
    return { of, asked: [main.requests.length - from[0]!, spare.requests.length - from[1]!] };
  };
  const draft = () => post("/api/specs/draft", { description: "Lend" });
  await call("PUT", "/api/models/thinking", { baseUrl: main.baseUrl, model: "practice-model" });

  // without a backup, a failure stays a failure
  first = "500";
  assert.match((await draft()).of("error")[0]!.message, /HTTP 500/);

  assert.equal((await call("PUT", "/api/models/thinkingBackup", { baseUrl: main.baseUrl, model: "practice-model" })).status, 400, "a model cannot replace itself");
  assert.equal((await call("PUT", "/api/models/codingBackup", { baseUrl: spare.baseUrl, model: "spare" })).status, 409, "there is no coding model yet");
  assert.equal((await call("PUT", "/api/models/thinkingBackup", { baseUrl: spare.baseUrl, model: "spare" })).status, 200);

  // an error, then an answer that is no spec
  second = spec;
  for (const failure of ["500", "Hello!"]) {
    first = failure;
    const got = await draft();
    assert.deepEqual([got.of("backup")[0]!.from, got.of("backup")[0]!.to], ["practice-model", "spare"]);
    assert.match(got.of("document")[0]!.body, /R1 Lend/);
    assert.equal(got.of("error").length, 0);
  }

  // the next request starts with the first model again
  first = spec;
  assert.deepEqual((await draft()).asked, [1, 0]);

  // Verify goes on with the backup, and keeps the verdicts it had
  first = "500";
  second = "Verdict: not met\nWhy: No.";
  const verify = await post("/api/specs/lend/verify", { numbers: [1, 2] });
  assert.deepEqual(verify.of("verdict").map((e) => e.verdict.result), ["not met", "not met"]);
  assert.deepEqual([verify.of("backup").length, ...verify.asked], [1, 1, 2]);
  first = "I am not sure what you want.";
  assert.equal((await post("/api/specs/lend/verify", { numbers: [1] })).of("verdict")[0]!.verdict.result, "not met");
  // a verdict the person may not like is still an answer
  first = "Verdict: cannot tell\nWhy: Hard to say.";
  assert.deepEqual((await post("/api/specs/lend/verify", { numbers: [1] })).asked, [1, 0]);

  // a task that cannot be applied twice
  first = "I would rather not.";
  second = '<file path="n.py">\nx = 1\n</file>';
  const built = await post("/api/specs/lend/tasks/1/build", {});
  assert.deepEqual(built.asked, [2, 1]);
  assert.equal(built.of("changes")[0]!.changes[0]!.path, "n.py");

  // both fail
  first = second = "500";
  assert.match((await draft()).of("error")[0]!.message, /practice-model failed: .*HTTP 500.* backup spare failed too: .*HTTP 500/);
  // a test message is for one model
  assert.deepEqual((await post("/api/try", { prompt: "hi" })).asked, [1, 0]);
  assert.deepEqual((await post("/api/try", { prompt: "hi", slot: "thinkingBackup" })).asked, [0, 1]);

  // the coding model has its own backup, which leaves with it
  await call("PUT", "/api/models/coding", { baseUrl: main.baseUrl, model: "practice-model" });
  assert.deepEqual((await post("/api/specs/lend/tasks/1/build", {})).asked, [1, 0]);
  await call("PUT", "/api/models/codingBackup", { baseUrl: spare.baseUrl, model: "spare" });
  second = '<file path="n.py">\nx = 1\n</file>';
  assert.equal((await post("/api/specs/lend/tasks/1/build", {})).of("changes").length, 1);
  await call("DELETE", "/api/models/coding");
  assert.equal(await settings.connection("codingBackup"), null);
  assert.equal((await settings.connection("thinkingBackup"))?.model, "spare");
  assert.equal((await call("DELETE", "/api/models/thinking")).status, 400);
});

test("R20 Stop does not bring in the backup", async (t) => {
  let started = () => {};
  const waiting = new Promise<void>((r) => (started = r));
  const main = await fakeModel(t, { answer: (_b, res) => void (res.writeHead(200), res.write(delta({ content: "# L" })), started()) });
  const spare = await fakeModel(t);
  const { call, url } = await app(t);
  await call("PUT", "/api/models/thinking", { baseUrl: main.baseUrl, model: "practice-model" });
  await call("PUT", "/api/models/thinkingBackup", { baseUrl: spare.baseUrl, model: "practice-model" });
  const stop = new AbortController();
  const asked = fetch(`${url}/api/specs/draft`, { method: "POST", headers: { "content-type": "application/json" }, body: JSON.stringify({ description: "Lend" }), signal: stop.signal }).then((r) => r.text());
  await waiting;
  stop.abort();
  await assert.rejects(asked);
  await sleep(200);
  assert.equal(main.aborted, 1);
  assert.equal(spare.requests.length, 0);
});

test("R7 R9 the answer streams, with reasoning apart and figures at the end", async (t) => {
  const fake = await fakeModel(t);
  const { url, call } = await app(t);
  await call("PUT", "/api/models/thinking", { baseUrl: fake.baseUrl, model: "practice-model" });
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
  await call("PUT", "/api/models/thinking", { baseUrl: fake.baseUrl, model: "practice-model" });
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
    [status(404, { message: "no" }), /cannot answer with "m"/],
    [status(400, { message: "9000 tokens", code: "context_length_exceeded" }), /too long for this model/],
    [status(429, "busy"), /busy or over its limit/],
    [status(503, { message: "" }), /still loading/],
    [status(400, { message: "Please pass a valid API key" }), /rejected the API key/],
    [status(402, { message: "Insufficient Balance" }), /no credit left/],
    [status(429, { message: "quota", code: "insufficient_quota" }), /no credit left/],
    [status(403, { message: "not in your country" }), /refused the request.*not in your country/],
    [streamed(delta({ content: "a" }, "content_filter"), sse("[DONE]")), /safety filter/],
    [status(500, "boom"), /HTTP 500\): boom/],
    [streamed(delta({ content: "a" }, "length"), sse("[DONE]")), /cut off/],
    [streamed(delta({ reasoning_content: "hmm" }), delta({ content: "a" })), /before it was finished, without saying why. It ran for \d+ seconds and sent 3 characters of thinking and 1 characters of answer/],
    [streamed(""), /sent nothing/],
    [streamed('{"error":{"message":"the queue is full"}}'), /stopped: the queue is full/],
    [streamed(delta({ content: "a" }), '{"detail":"took too long"}\n'), /stopped: took too long/],
    [streamed('event: error\ndata: {"object":"error","message":"the engine died"}\n\n', sse("[DONE]")), /stopped: the engine died/],
    [streamed("upstream timed out"), /instead of an answer: upstream timed out/],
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
  await assert.rejects(listModels({ api: "openai", baseUrl: `http://127.0.0.1:${(page.address() as AddressInfo).port}/v1` }), /not like a model server/);
});

test("R11 a failure during an answer reaches the screen", async (t) => {
  const fake = await fakeModel(t, streamed(delta({ content: "half" })));
  const { url, call } = await app(t);
  await call("PUT", "/api/models/thinking", { baseUrl: fake.baseUrl, model: "practice-model" });
  const events = await ask(url, "hi");
  assert.deepEqual(events.map((e) => e.type), ["text", "error"]);
});

test("R12 the state is checked without running the model", async (t) => {
  const fake = await startFakeModel();
  const { call } = await app(t);
  assert.equal((await call("GET", "/api/models/thinking/status")).status, 409);
  await call("PUT", "/api/models/thinking", { baseUrl: fake.baseUrl, model: "practice-model" });
  assert.deepEqual((await call("GET", "/api/models/thinking/status")).data, { ok: true });
  assert.equal(fake.requests.length, 0);
  await fake.close();
  const { data } = await call("GET", "/api/models/thinking/status");
  assert.equal(data.ok, false);
  assert.match(data.message, /Nothing is listening/);
});

test("R5 a connection saved before there were two protocols still works", async (t) => {
  const { dir, settings } = await app(t);
  await mkdir(join(dir, "home"));
  await writeFile(settings.path, JSON.stringify({ connection: { baseUrl: "http://127.0.0.1:1/v1", model: "m" } }));
  assert.equal((await settings.connection())?.api, "openai");
});

test("R7 R9 the ways providers differ are all read", async (t) => {
  // Mistral: reasoning as a list of parts, and no stream_options
  let calls = 0;
  const mistral = await fakeModel(t, {
    answer: (body, res) => {
      calls++;
      if ("stream_options" in body) return void res.writeHead(422).end('{"detail":[{"type":"extra_forbidden","loc":["body","stream_options"]}]}');
      const parts = [{ type: "thinking", thinking: [{ type: "text", text: "hmm" }] }, { type: "text", text: "yes" }];
      res.writeHead(200).end(delta({ content: parts }, "stop"));
    },
  });
  const answer = await run(mistral.baseUrl);
  assert.deepEqual([answer.text, answer.thinking, calls], ["yes", "hmm", 2]);
  // OpenAI: reasoning is counted but not shown
  const usage = { prompt_tokens: 5, completion_tokens: 40, completion_tokens_details: { reasoning_tokens: 30 } };
  const openai = await fakeModel(t, streamed(delta({ content: "yes" }, "stop"), sse({ choices: [], usage }), sse("[DONE]")));
  assert.equal((await run(openai.baseUrl)).stats.hiddenTokens, 30);
  // The whole answer at once, though a stream was asked for
  const whole = await fakeModel(t, streamed(JSON.stringify({ choices: [{ message: { content: "yes", reasoning_content: "hmm" }, finish_reason: "stop" }] }, null, 2)));
  const all = await run(whole.baseUrl);
  assert.deepEqual([all.text, all.thinking], ["yes", "hmm"]);
});

test("R13 hosted providers keep the address they are listed with", () => {
  for (const p of PROVIDERS) assert.equal(normalizeBaseUrl(p.baseUrl, p.api), p.baseUrl);
});

test("R15 models that cannot chat are left out", async (t) => {
  const fake = await fakeModel(t, {
    models: [
      { id: "chat", max_context_length: 1000, capabilities: { completion_chat: true } },
      { id: "embed", capabilities: { completion_chat: false } },
      { id: "image", architecture: { output_modalities: ["image"] } },
      { id: "retired", active: false },
      { id: "unknown", context_window: 2000 },
    ],
  });
  const { models } = await listModels({ api: "openai", baseUrl: fake.baseUrl });
  assert.deepEqual(models, [{ id: "chat", contextLength: 1000 }, { id: "unknown", contextLength: 2000 }]);
});

/** A stand-in for the Anthropic API. */
async function fakeAnthropic(t: TestContext, options: { answer?: (res: http.ServerResponse) => void; adaptive?: boolean } = {}) {
  const fake = { url: "", requests: [] as any[], keys: [] as (string | undefined)[], aborted: 0 };
  const model = (id: string, lifecycle: string) => ({
    type: "model",
    id,
    display_name: id,
    lifecycle,
    max_input_tokens: 200_000,
    max_tokens: 32_000,
    capabilities: { thinking: { supported: true, types: { adaptive: { supported: options.adaptive ?? true } } } },
  });
  const server = http.createServer(async (req, res) => {
    const key = req.headers.authorization?.replace("Bearer ", "");
    fake.keys.push(key);
    const json = (status: number, data: unknown) => void res.writeHead(status, { "content-type": "application/json" }).end(JSON.stringify(data));
    if (key !== "k1") return json(401, { type: "error", error: { type: "authentication_error", message: "bad key" } });
    if (req.url?.startsWith("/v1/models/")) return json(200, model("m", "active"));
    if (req.url?.startsWith("/v1/models")) return json(200, { data: [model("m", "active"), model("old", "retired")], has_more: false, first_id: "m", last_id: "old" });
    let text = "";
    for await (const chunk of req) text += chunk;
    fake.requests.push(JSON.parse(text));
    res.on("close", () => void (res.writableFinished || fake.aborted++));
    (options.answer ?? ((r) => claude(r, "end_turn")))(res);
  });
  await new Promise<void>((r) => server.listen(0, "127.0.0.1", r));
  t.after(() => {
    server.close();
    server.closeAllConnections();
  });
  fake.url = `http://127.0.0.1:${(server.address() as AddressInfo).port}`;
  return fake;
}

const event = (data: { type: string }) => `event: ${data.type}\n${sse(data)}`;
const opening = [
  { type: "message_start", message: { id: "x", type: "message", role: "assistant", model: "m", content: [], stop_reason: null, usage: { input_tokens: 9, output_tokens: 1 } } },
  { type: "content_block_start", index: 0, content_block: { type: "thinking", thinking: "", signature: "" } },
  { type: "content_block_delta", index: 0, delta: { type: "thinking_delta", thinking: "hmm" } },
  { type: "content_block_stop", index: 0 },
  { type: "content_block_start", index: 1, content_block: { type: "text", text: "" } },
  { type: "content_block_delta", index: 1, delta: { type: "text_delta", text: "yes" } },
];

/** Streams an answer that ends for the given reason, or stops halfway without one. */
function claude(res: http.ServerResponse, reason?: string) {
  res.writeHead(200, { "content-type": "text/event-stream" });
  res.write(opening.map(event).join(""));
  if (!reason) return;
  const end = [
    { type: "content_block_stop", index: 1 },
    { type: "message_delta", delta: { stop_reason: reason, stop_sequence: null }, usage: { input_tokens: 9, output_tokens: 20 } },
    { type: "message_stop" },
  ];
  res.end(end.map(event).join(""));
}

test("R6 R14 the Anthropic API is connected and answers, with only the key that was typed", async (t) => {
  const fake = await fakeAnthropic(t);
  const { url, call } = await app(t);
  const before = process.env.ANTHROPIC_API_KEY;
  process.env.ANTHROPIC_API_KEY = "k1"; // must not be picked up
  t.after(() => void (before === undefined ? delete process.env.ANTHROPIC_API_KEY : (process.env.ANTHROPIC_API_KEY = before)));
  assert.match((await call("POST", "/api/look", { api: "anthropic", address: fake.url })).data.error, /rejected the API key/);
  assert.ok(!fake.keys.includes("k1"));

  const { data } = await call("POST", "/api/look", { api: "anthropic", address: fake.url, apiKey: "k1" });
  assert.deepEqual(data.models, [{ id: "m", contextLength: 200_000 }]);
  assert.equal((await call("PUT", "/api/models/thinking", { api: "anthropic", baseUrl: fake.url, model: "m", apiKey: "k1" })).data.api, "anthropic");
  assert.deepEqual((await call("GET", "/api/models/thinking/status")).data, { ok: true });
  assert.equal(fake.requests.length, 0);

  const events = await ask(url, "hello");
  assert.deepEqual(events.slice(0, 2), [{ type: "thinking", text: "hmm" }, { type: "text", text: "yes" }]);
  const last = events.at(-1)!;
  assert.ok(last.type === "done" && last.stats.promptTokens === 9 && last.stats.answerTokens === 20 && last.stats.firstTokenSeconds !== undefined);
  assert.equal(fake.requests[0].max_tokens, 32_000);
  assert.deepEqual(fake.requests[0].thinking, { type: "adaptive", display: "summarized" });
  assert.equal((await call("PUT", "/api/models/thinking", { api: "other", baseUrl: fake.url, model: "m" })).status, 400);
});

const runClaude = (baseUrl: string, idle?: number, signal = new AbortController().signal) =>
  chat({ api: "anthropic", baseUrl, model: "m", apiKey: "k1" }, "hi", { signal, onText: () => {}, onThinking: () => {} }, idle);

test("R14 a model without this kind of reasoning is not asked for it", async (t) => {
  const fake = await fakeAnthropic(t, { adaptive: false });
  await runClaude(fake.url);
  assert.equal(fake.requests[0].thinking, undefined);
});

test("R8 R14 Stop ends the request at the Anthropic API", async (t) => {
  const fake = await fakeAnthropic(t, { answer: (res) => claude(res) });
  const stop = new AbortController();
  const answer = runClaude(fake.url, undefined, stop.signal);
  setTimeout(() => stop.abort(), 200);
  await assert.rejects(answer, { name: "AbortError" });
  for (let i = 0; i < 40 && fake.aborted === 0; i++) await sleep(25);
  assert.equal(fake.aborted, 1);
});

test("R10 R11 R14 failures of the Anthropic API say what happened", async (t) => {
  const failing = (status: number, type: string, message: string) => (res: http.ServerResponse) =>
    void res.writeHead(status, { "content-type": "application/json" }).end(JSON.stringify({ type: "error", error: { type, message } }));
  const cases: [(res: http.ServerResponse) => void, RegExp][] = [
    [failing(400, "invalid_request_error", "prompt is too long: 9 tokens > 8 maximum"), /too long for this model/],
    [failing(402, "billing_error", "pay"), /no credit left/],
    [failing(429, "rate_limit_error", "slow down"), /over its limit.*slow down/],
    [failing(529, "overloaded_error", "busy"), /overloaded/],
    [(res) => claude(res, "refusal"), /declined to answer/],
    [(res) => claude(res, "max_tokens"), /cut off/],
    [(res) => claude(res), /sent nothing for/],
    [(res) => (claude(res), void res.write(event({ type: "error", error: { type: "overloaded_error", message: "busy now" } } as { type: string }))), /busy now/],
    [(res) => (claude(res), void res.end()), /stopped before it was finished/],
  ];
  for (const [answer, expected] of cases) {
    const fake = await fakeAnthropic(t, { answer });
    await assert.rejects(runClaude(fake.url, 300), expected);
  }
  const gone = await startFakeModel();
  await gone.close();
  await assert.rejects(runClaude(gone.baseUrl.replace("/v1", "")), /Nothing is listening/);
});
