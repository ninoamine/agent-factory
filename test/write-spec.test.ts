import assert from "node:assert/strict";
import { mkdir, mkdtemp, readFile, rm, symlink, writeFile } from "node:fs/promises";
import type { AddressInfo } from "node:net";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { test, type TestContext } from "node:test";
import { delta, startFakeModel } from "../scripts/fake-model.ts";
import { createApp } from "../src/server/app.ts";
import { Settings } from "../src/server/settings.ts";
import { compare, parseSpec, problems, readAnswer, slug } from "../src/shared/spec.ts";
import type { TryEvent } from "../src/shared/types.ts";

const SPEC = `# Lend a book

## Goal

A librarian lends a book to a member.

## Requirements

- R1 A book that is out cannot be lent.
- R2 The due date is 21 days later.

## Out of scope

- Fines.
`;
const ASKING = `${SPEC}\n## Open questions\n\n- How many books at once?\n`;

/** An app on an empty project, connected to a model that gives this answer. */
async function setup(t: TestContext, answer = SPEC) {
  const dir = await mkdtemp(join(tmpdir(), "af-spec-"));
  const project = join(dir, "library");
  await mkdir(project);
  const model = { answer, prompts: [] as string[] };
  const fake = await startFakeModel({
    answer: (body, res) => {
      model.prompts.push((body.messages as { content: string }[])[0]!.content);
      res.writeHead(200).end(delta({ content: model.answer }, "stop"));
    },
  });
  const settings = new Settings(join(dir, "home"));
  await settings.saveConnection({ api: "openai", baseUrl: fake.baseUrl, model: "practice-model" });
  const server = createApp({ project, settings, version: "1", ui: dir });
  await new Promise<void>((r) => server.listen(0, "127.0.0.1", r));
  t.after(async () => {
    server.close();
    server.closeAllConnections();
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
  const draft = async (body: unknown) => (await (await send("POST", "/api/specs/draft", body)).text()).trim().split("\n").map((l) => JSON.parse(l) as TryEvent);
  const put = async (id: string, text: string) => {
    await mkdir(join(project, "specs", id), { recursive: true });
    await writeFile(join(project, "specs", id, "spec.md"), text);
  };
  return { dir, project, model, call, draft, put, file: (id: string) => readFile(join(project, "specs", id, "spec.md"), "utf8") };
}

const specOf = (events: TryEvent[]): string => {
  const e = events.find((x) => x.type === "spec");
  assert.ok(e?.type === "spec", JSON.stringify(events));
  return e.body;
};

test("R1 the project's specs are listed, unreadable ones with the reason", async (t) => {
  const { call, put } = await setup(t);
  assert.deepEqual((await call("GET", "/api/specs")).data, { specs: [] });
  await put("lend", `---\nid: lend\nstatus: approved\n---\n${ASKING}`);
  await put("notes", "just text");
  await mkdir(join((await setup(t)).project, "specs", "empty"), { recursive: true });
  const { specs } = (await call("GET", "/api/specs")).data;
  assert.deepEqual(specs[0], { id: "lend", title: "Lend a book", status: "approved", requirements: 2, questions: 1 });
  assert.match(specs[1].problem, /no title and no requirements/);
});

test("R2 R4 R8 a description becomes a spec, and nothing is written", async (t) => {
  const { project, model, call, draft, put } = await setup(t, ASKING);
  await writeFile(join(project, "README.md"), "The library app. " + "x".repeat(10_000));
  await writeFile(join(project, "secret.ts"), "const secret = 1");
  await put("other", "# Return a book\n\n## Requirements\n\n- R1 a\n");
  const events = await draft({ description: "lend books" });
  assert.equal(specOf(events), ASKING);
  assert.deepEqual(events.map((e) => e.type), ["text", "spec", "done"]);
  const prompt = model.prompts[0]!;
  for (const part of ["lend books", "The library app.", "Return a book"]) assert.ok(prompt.includes(part), part);
  assert.ok(!prompt.includes("secret") && prompt.length < 10_000);
  assert.equal((await call("GET", "/api/specs")).data.specs.length, 1);
  assert.equal((await call("POST", "/api/specs/draft", {})).status, 400);
});

test("R2 what models add around a spec is removed, and missing numbers are given", () => {
  assert.equal(readAnswer("Here is the spec:\n\n```markdown\n" + SPEC + "```\nTell me what you think."), SPEC);
  assert.equal(readAnswer(`---\nid: x\n---\n${SPEC}`), SPEC);
  const messy = "# Spec: Lend\n\n## Goal:\nLend.\n\n## **Requirements**\n1. **R1:** One.\n2. **R1** - Two.\n* R2a Three\n  - with a detail\n\n## Open Questions\n- None.\n";
  const spec = parseSpec(readAnswer(messy)!);
  assert.equal(spec.title, "Lend");
  assert.deepEqual(spec.requirements, [
    { number: 1, text: "One." },
    { number: 2, text: "Two." },
    { number: 3, text: "Three\n  - with a detail" },
  ]);
  assert.deepEqual(spec.sections.map((s) => s.title), ["Goal", "Requirements"]);
});

test("R3 the model is told to use the language of the description", async (t) => {
  const { model, draft } = await setup(t);
  await draft({ description: "prêter un livre" });
  assert.match(model.prompts[0]!, /language the person used/);
  assert.equal(slug("Prêter un livre à l'écran"), "preter-un-livre-a-l-ecran");
  assert.equal(slug("貸出"), "spec");
});

test("R5 answers and a change are sent with the current spec", async (t) => {
  const { model, draft } = await setup(t, SPEC + "\n");
  await draft({ body: ASKING, answers: [{ question: "How many books at once?", answer: "Five" }, { question: "x", answer: " " }], change: "Allow renewals" });
  const prompt = model.prompts[0]!;
  for (const part of ["R2 The due date", "Answer: Five", "Allow renewals"]) assert.ok(prompt.includes(part), part);
  assert.ok(!prompt.includes("Question: x"));
});

test("R6 changes are found by number, and new requirements come after the highest", () => {
  const before = parseSpec(SPEC);
  const after = parseSpec(readAnswer(SPEC.replace("- R2 The due date is 21 days later.", "- R1 Members only.\n- A reminder is sent."), before)!);
  assert.deepEqual(after.requirements.map((r) => r.number), [1, 3, 4]);
  const { added, changed, removed } = compare(before, after);
  assert.deepEqual([[...added], [...changed], removed.map((r) => r.number)], [[3, 4], [], [2]]);
  assert.deepEqual([...compare(before, parseSpec(SPEC.replace("21", "14"))).changed], [2]);
  assert.deepEqual(compare(before, parseSpec(SPEC.replace("# Lend a book", "# Lend").replace("- Fines.", "- Fees."))).others, ["Title", "Out of scope"]);
});

test("R9 what is missing for approval is said, by the page and by the server", async (t) => {
  const cases: [string, RegExp][] = [
    [ASKING, /One question is still open/],
    [SPEC.replace("- R2 ", "- "), /has no number/],
    [SPEC.replace("- R2 ", "- R1 "), /R1 is used twice/],
    [SPEC.replace("A librarian lends a book to a member.", ""), /no goal/],
    ["# T\n\n## Goal\n\ng\n", /no requirement/],
  ];
  for (const [body, expected] of cases) assert.match(problems(parseSpec(body)).join(" "), expected);
  assert.deepEqual(problems(parseSpec(SPEC)), []);
  const { call } = await setup(t);
  const refused = await call("POST", "/api/specs", { body: ASKING, status: "approved" });
  assert.equal(refused.status, 400);
  assert.match(refused.data.error, /cannot be approved yet/);
  assert.match((await call("POST", "/api/specs", { body: "text", status: "draft" })).data.error, /needs a title/);
});

test("R8 R10 saving writes the file, and a changed approved spec is a draft again", async (t) => {
  const { call, file } = await setup(t);
  const first = await call("POST", "/api/specs", { body: SPEC, status: "approved" });
  assert.equal(first.status, 201);
  assert.equal(first.data.id, "lend-a-book");
  assert.equal(await file("lend-a-book"), `---\nid: lend-a-book\ntitle: Lend a book\nstatus: approved\n---\n${SPEC}`);
  const { data } = await call("PUT", "/api/specs/lend-a-book", { body: SPEC.replace("21", "14"), status: "draft", version: first.data.version });
  assert.equal(data.status, "draft");
  assert.match(await file("lend-a-book"), /status: draft[\s\S]*14 days/);
  assert.equal((await call("POST", "/api/specs", { body: SPEC, status: "draft" })).data.id, "lend-a-book-2");
});

test("R11 a file changed on disk is not overwritten, and unknown header fields stay", async (t) => {
  const { call, put, file } = await setup(t);
  await put("lend", `---\r\nid: lend\r\ndepends_on: [a]\r\n---\r\n${SPEC.replaceAll("\n", "\r\n")}`);
  const { data } = await call("GET", "/api/specs/lend");
  assert.equal(data.body, SPEC);
  const saved = await call("PUT", "/api/specs/lend", { body: SPEC, status: "draft", version: data.version });
  assert.match(await file("lend"), /^---\nid: lend\ndepends_on: \[a\]\ntitle: Lend a book\nstatus: draft\n---\n/);
  await put("lend", "# Mine\n");
  const refused = await call("PUT", "/api/specs/lend", { body: SPEC, status: "draft", version: saved.data.version });
  assert.equal(refused.status, 409);
  assert.equal(await file("lend"), "# Mine\n");
});

test("R11 names and links that lead out of the project are refused", async (t) => {
  const { dir, project, call } = await setup(t);
  for (const id of ["../home", "..\\home", ".git"]) assert.notEqual((await call("GET", `/api/specs/${encodeURIComponent(id)}`)).status, 200, id);
  assert.equal((await call("GET", "/api/specs/nope")).status, 404);
  if (process.platform === "win32") return; // links need special rights there
  await mkdir(join(project, "specs"));
  await symlink(join(dir, "home"), join(project, "specs", "out"));
  assert.match((await call("GET", "/api/specs/out")).data.error, /outside the project/);
  assert.equal((await call("PUT", "/api/specs/out", { body: SPEC, status: "draft", version: "x" })).status, 400);
});

test("R12 an answer that is not a spec is reported after its text", async (t) => {
  const { draft } = await setup(t, "I cannot do that.");
  const events = await draft({ description: "x" });
  assert.deepEqual(events.map((e) => e.type), ["text", "error"]);
  assert.match((events[1] as { message: string }).message, /did not answer with a spec/);
});
