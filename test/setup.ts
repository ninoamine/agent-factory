import { mkdir, mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import type { AddressInfo } from "node:net";
import { tmpdir } from "node:os";
import { join } from "node:path";
import type { TestContext } from "node:test";
import { delta, startFakeModel } from "../scripts/fake-model.ts";
import { createApp } from "../src/server/app.ts";
import { Settings } from "../src/server/settings.ts";
import type { TryEvent } from "../src/shared/types.ts";

/** An app on an empty project, connected to a model that gives these answers in turn. The last one is given again and again. */
export async function setup(t: TestContext, ...answers: string[]) {
  const dir = await mkdtemp(join(tmpdir(), "af-spec-"));
  const project = join(dir, "library");
  await mkdir(project);
  const model = { answers, prompts: [] as string[] };
  const fake = await startFakeModel({
    answer: (body, res) => {
      model.prompts.push((body.messages as { content: string }[])[0]!.content);
      res.writeHead(200).end(delta({ content: model.answers.length > 1 ? model.answers.shift() : model.answers[0] }, "stop"));
    },
  });
  const settings = new Settings(join(dir, "home"));
  await settings.saveConnection({ api: "openai", baseUrl: fake.baseUrl, model: "practice-model" });
  const server = createApp({ project, settings, version: "1", ui: dir });
  await new Promise<void>((r) => server.listen(0, "127.0.0.1", r));
  t.after(async () => {
    server.close();
    server.closeAllConnections();
    await server.checksEnded();
    await fake.close();
    await rm(dir, { recursive: true, force: true });
  });
  const url = `http://127.0.0.1:${(server.address() as AddressInfo).port}`;
  const send = (method: string, path: string, body?: unknown) =>
    fetch(url + path, { method, ...(body !== undefined && { headers: { "content-type": "application/json" }, body: JSON.stringify(body) }) });
  const call = async (method: string, path: string, body?: unknown) => {
    const res = await send(method, path, body);
    return { status: res.status, data: (await res.json()) as any };
  };
  const events = async (path: string, body: unknown) => (await (await send("POST", path, body)).text()).trim().split("\n").map((l) => JSON.parse(l) as TryEvent);
  /** Reads an answer to its end, or until it is stopped. Returns the HTTP status. */
  const long = async (path: string, body: unknown, signal?: AbortSignal): Promise<number> => {
    let status = 0;
    try {
      const res = await fetch(url + path, { method: "POST", headers: { "content-type": "application/json" }, body: JSON.stringify(body), ...(signal && { signal }) });
      status = res.status;
      await res.text();
    } catch (err) {
      if (!signal?.aborted) throw err;
    }
    return status;
  };
  const draft = (body: unknown) => events("/api/specs/draft", body);
  const put = async (id: string, text: string) => {
    await mkdir(join(project, "specs", id), { recursive: true });
    await writeFile(join(project, "specs", id, "spec.md"), text);
  };
  return { dir, project, model, call, events, long, draft, put, file: (id: string) => readFile(join(project, "specs", id, "spec.md"), "utf8") };
}
