import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { chmod, mkdir, readFile, stat, symlink, writeFile } from "node:fs/promises";
import { dirname, join } from "node:path";
import { test, type TestContext } from "node:test";
import { readChanges } from "../src/server/build.ts";
import { ProjectFiles, safePath } from "../src/server/files.ts";
import { diff, hunks } from "../src/shared/diff.ts";
import { parseSpec } from "../src/shared/spec.ts";
import { markDone, parseTasks, readTasks, uncovered } from "../src/shared/tasks.ts";
import type { FileChange, TryEvent } from "../src/shared/types.ts";
import { setup } from "./setup.ts";

const BODY = "# Lend a book\n\n## Goal\n\nLend.\n\n## Requirements\n\n- R1 A book that is out cannot be lent.\n- R2 The due date is 21 days later.\n- R3 A loan is listed.\n";
const SPEC = (status = "approved") => `---\nid: lend\nstatus: ${status}\n---\n${BODY}`;
const TASKS = `# Tasks: Lend a book

## T1 Store loans

- Covers: R1
- State: to do

Keep loans in memory.

## T2 Set the due date

- Covers: R2, R3
- State: to do

Add 21 days.
`;
const file = (path: string, text: string) => `<file path="${path}">\n${text}</file>`;

/** A project with an approved spec, its saved tasks and these files. */
async function ready(t: TestContext, files: Record<string, string>, ...answers: string[]) {
  const s = await setup(t, ...answers);
  await s.put("lend", SPEC());
  const write = async (path: string, text: string) => {
    await mkdir(dirname(join(s.project, path)), { recursive: true });
    await writeFile(join(s.project, path), text);
  };
  for (const [path, text] of Object.entries(files)) await write(path, text);
  const saved = await s.call("PUT", "/api/specs/lend/tasks", { body: TASKS });
  assert.equal(saved.status, 200, JSON.stringify(saved.data));
  const read = (path: string) => readFile(join(s.project, path), "utf8");
  const build = (body: unknown = {}, task = 1) => s.events(`/api/specs/lend/tasks/${task}/build`, body);
  return { ...s, write, read, build };
}

const of = <T extends TryEvent["type"]>(events: TryEvent[], type: T) => events.filter((e): e is Extract<TryEvent, { type: T }> => e.type === type);
function changesOf(events: TryEvent[]): FileChange[] {
  const found = of(events, "changes")[0];
  assert.ok(found, JSON.stringify(events));
  return found.changes;
}

test("R1 an approved spec becomes numbered tasks, a draft does not", async (t) => {
  const { call, events, put, model } = await setup(t, "Sure!\n\n```markdown\n## Task 1: **Store loans**\n**Covers:** R1-R2, R9\n\nKeep them.\n\n## T2. List\n- Requirements: R3\n\nShow them.\n```");
  await put("lend", SPEC("draft"));
  assert.equal((await call("POST", "/api/specs/lend/tasks/draft", {})).status, 409);
  await put("lend", SPEC());
  const body = of(await events("/api/specs/lend/tasks/draft", {}), "document")[0]!.body;
  assert.deepEqual(parseTasks(body), [
    { number: 1, title: "Store loans", covers: [1, 2], done: false, text: "Keep them." },
    { number: 2, title: "List", covers: [3], done: false, text: "Show them." },
  ]);
  assert.ok(model.prompts[0]!.includes("R2 The due date") && model.prompts[0]!.includes("no code yet"));
  assert.equal((await call("GET", "/api/specs/lend/tasks")).data.body, null); // R4: nothing saved
});

test("R1 an answer without tasks is reported", async (t) => {
  const { events, put } = await setup(t, "I cannot.");
  await put("lend", SPEC());
  assert.match(of(await events("/api/specs/lend/tasks/draft", {}), "error")[0]!.message, /did not answer with a list of tasks/);
});

test("R2 requirements without a task are found", () => {
  assert.deepEqual(uncovered(parseSpec(BODY), parseTasks(TASKS)), []);
  assert.deepEqual(uncovered(parseSpec(BODY), parseTasks(TASKS.replace("R2, R3", "none"))), [2, 3]);
});

test("R3 a change by the model leaves done tasks as they were", () => {
  const before = parseTasks(markDone(TASKS, 1));
  const after = parseTasks(readTasks("## T1 Something else\n\n- Covers: R3\n\nx\n\n## T3 New\n\n- Covers: R2\n\ny\n\n## T3 Twice\n\n- Covers: R3\n\nz", parseSpec(BODY), before)!);
  assert.deepEqual(after.map((x) => [x.number, x.title, x.done]), [[1, "Store loans", true], [3, "New", false], [4, "Twice", false]]);
});

test("R4 R5 tasks are saved over the opened version only, and an older spec is noticed", async (t) => {
  const { call, project, put } = await ready(t, {}, "");
  const path = join(project, "specs", "lend", "tasks.md");
  const opened = (await call("GET", "/api/specs/lend/tasks")).data;
  assert.deepEqual([opened.body, opened.stale], [TASKS, false]);
  await put("lend", SPEC().replace("21 days", "14 days"));
  assert.equal((await call("GET", "/api/specs/lend/tasks")).data.stale, true);
  await writeFile(path, "# mine");
  assert.equal((await call("PUT", "/api/specs/lend/tasks", { body: TASKS, version: opened.version })).status, 409);
  assert.equal(await readFile(path, "utf8"), "# mine");
  assert.equal((await call("GET", "/api/specs")).data.specs.length, 1);
});

test("R6 R8 a task is built, shown, and written only when accepted", async (t) => {
  const answer = `I added the store.\n\n${file("src/loans.py", "loans = []\n")}\n\n<edit path="main.py">\n<<<<<<< SEARCH\nimport a\n=======\nimport a\nimport loans\n>>>>>>> REPLACE\n</edit>\n\n<delete path="old.py"/>`;
  const { build, call, read, model } = await ready(t, { "main.py": "import a\n\nrun()\n", "old.py": "x\n" }, answer);
  const events = await build();
  assert.deepEqual(of(events, "read")[0]!.files, ["main.py", "old.py"]);
  const changes = changesOf(events);
  assert.deepEqual(changes, [
    { path: "main.py", before: "import a\n\nrun()\n", after: "import a\nimport loans\n\nrun()\n" },
    { path: "old.py", before: "x\n", after: null },
    { path: "src/loans.py", before: null, after: "loans = []\n" },
  ]);
  for (const part of ["R1 A book that is out", "T1 Store loans", "run()"]) assert.ok(model.prompts[0]!.includes(part), part);
  assert.equal(await read("main.py"), "import a\n\nrun()\n");
  const { status, data } = await call("POST", "/api/specs/lend/tasks/1/accept", { changes });
  assert.equal(status, 200);
  assert.deepEqual(parseTasks(data.body).map((x) => x.done), [true, false]);
  assert.equal(await read("main.py"), "import a\nimport loans\n\nrun()\n");
  assert.equal(await read("src/loans.py"), "loans = []\n");
  await assert.rejects(read("old.py"));
  assert.equal((await call("GET", "/api/specs")).data.specs[0].done, 1);
});

test("R6 a project too large for the model is narrowed down by the model", async (t) => {
  const big = "x = 1\n".repeat(12_000);
  const { build, model } = await ready(t, { "a.py": big, "b.py": "b = 1\n", "c.py": "c = 1\n" }, "- `b.py` (6 characters)\nnope.py", file("b.py", "b = 2\n"));
  const events = await build();
  assert.match(model.prompts[0]!, /First choose the files/);
  assert.deepEqual(of(events, "read")[0]!.files, ["b.py"]);
  assert.ok(!model.prompts[1]!.includes("c = 1") && model.prompts[1]!.includes("c.py"));
  assert.equal(changesOf(events)[0]!.after, "b = 2\n");
});

test("R7 ignored, secret, binary and huge files are not sent", async (t) => {
  const { build, model, project, write } = await ready(t, { ".gitignore": "ignored.txt\n", "ignored.txt": "IGNORED", ".env": "PASSWORD=1", ".env.example": "PASSWORD=", "k/server.pem": "PEM", "package-lock.json": "LOCK", "ok.py": "ok\n" }, file("n.py", "n\n"));
  await write("bin.dat", "a\0b");
  await write("huge.txt", "HUGE".repeat(30_000));
  execFileSync("git", ["init", "-q"], { cwd: project });
  assert.deepEqual(of(await build(), "read")[0]!.files, [".env.example", ".gitignore", "ok.py"]);
  assert.doesNotMatch(model.prompts[0]!, /IGNORED|PASSWORD=1|PEM|LOCK|HUGE/);
});

test("R7 without git, installed and hidden folders are skipped", async (t) => {
  const { project, write } = await ready(t, { "node_modules/x/i.js": "", ".venv/a.py": "", ".github/ci.yml": "", "a/b.py": "" }, "");
  await write("top.py", "");
  assert.deepEqual(await new ProjectFiles(project).list(), [".github/ci.yml", "a/b.py", "top.py"]);
});

test("R9 a proposal or a done task is changed from what the person says", async (t) => {
  const { build, call, model, read } = await ready(t, {}, file("a.py", "one\n"), file("b.py", "two\n"), file("a.py", "fixed\n"));
  const first = changesOf(await build());
  assert.equal((await call("POST", "/api/specs/lend/tasks/1/build", { changes: first })).status, 400);
  const second = changesOf(await build({ changes: first, note: "also b" }));
  assert.deepEqual(second.map((c) => [c.path, c.before, c.after]), [["a.py", null, "one\n"], ["b.py", null, "two\n"]]);
  assert.ok(model.prompts[1]!.includes("also b") && model.prompts[1]!.includes("one\n") && model.prompts[1]!.includes("not accepted yet"));
  await call("POST", "/api/specs/lend/tasks/1/accept", { changes: second });
  assert.equal((await call("POST", "/api/specs/lend/tasks/1/build", {})).status, 400);
  const third = changesOf(await build({ note: "it crashes" }));
  assert.deepEqual(third, [{ path: "a.py", before: "one\n", after: "fixed\n" }]);
  assert.equal(await read("a.py"), "one\n");
});

test("R10 nothing is written when one file changed on disk", async (t) => {
  const { build, call, read, write } = await ready(t, { "z.py": "z\n" }, file("a.py", "a\n") + "\n" + file("z.py", "new\n"));
  const changes = changesOf(await build());
  await write("z.py", "mine\n");
  const refused = await call("POST", "/api/specs/lend/tasks/1/accept", { changes });
  assert.equal(refused.status, 409);
  assert.match(refused.data.error, /z\.py changed on disk/);
  await assert.rejects(read("a.py"));
  assert.equal(await read("z.py"), "mine\n");
});

test("R8 line breaks and permissions of a file are kept", async (t) => {
  const { build, call, project, read } = await ready(t, { "run.sh": "a\r\nb\r\n" }, file("run.sh", "a\nc\n"));
  await chmod(join(project, "run.sh"), 0o755);
  await call("POST", "/api/specs/lend/tasks/1/accept", { changes: changesOf(await build()) });
  assert.equal(await read("run.sh"), "a\r\nc\r\n");
  if (process.platform !== "win32") assert.equal((await stat(join(project, "run.sh"))).mode & 0o777, 0o755);
});

test("R11 nothing outside the project or private in it can be touched", async (t) => {
  for (const bad of ["../x", "/etc/x", "C:\\x", "a/../../x", "", ".git/config", "a/.GIT/hooks/x", "specs/lend/spec.md", "Specs/x", ".env", "a/.env.local", "id_rsa", "a//b", "x\0"]) {
    assert.throws(() => safePath(bad), JSON.stringify(bad));
  }
  assert.equal(safePath("./src\\a.py"), "src/a.py");
  const { build, call, dir, project } = await ready(t, {}, file("../x", "x\n"));
  const events = await build();
  assert.match(of(events, "error")[0]!.message, /not a file inside the project/);
  assert.equal((await call("POST", "/api/specs/lend/tasks/1/accept", { changes: [{ path: "../x", before: null, after: "x" }] })).status, 400);
  if (process.platform === "win32") return; // links need special rights there
  await symlink(dir, join(project, "out"));
  const refused = await call("POST", "/api/specs/lend/tasks/1/accept", { changes: [{ path: "out/x", before: null, after: "x" }] });
  assert.match(refused.data.error, /goes through a link/);
});

test("R12 an answer that cannot be applied goes back once, with the reason", async (t) => {
  const bad = '<edit path="a.py">\n<<<<<<< SEARCH\nnope\n=======\nyes\n>>>>>>> REPLACE\n</edit>';
  const { build, model } = await ready(t, { "a.py": "a\n" }, bad, file("a.py", "b\n"));
  const events = await build();
  assert.match(of(events, "retry")[0]!.reason, /"nope" is not in a\.py/);
  assert.match(model.prompts[1]!, /could not be used: The SEARCH part/);
  assert.equal(changesOf(events)[0]!.after, "b\n");
  model.answers = [bad];
  const failed = await build();
  assert.equal(of(failed, "changes").length, 0);
  assert.match(of(failed, "error")[0]!.message, /could not be applied/);
});

test("R12 a file the model has not seen is not replaced", async (t) => {
  const { build, model } = await ready(t, { "data.txt": "x".repeat(200_000), "a.py": "a\n" }, file("data.txt", "gone\n"));
  assert.match(of(await build(), "error")[0]!.message, /data\.txt .*(may change|too large)/);
  assert.equal(model.prompts.length, 2);
});

test("R12 answers are read the way models write them", () => {
  const texts = new Map([["a.py", "x\n  y  \nx\n"], ["hidden.py", "h"]]);
  const shown = new Set(["a.py"]);
  const one = (answer: string) => [...readChanges(answer, texts, shown).values()][0];
  const edit = (search: string, replace: string) => `<edit path="a.py">\n<<<<<<< SEARCH\n${search}=======\n${replace}>>>>>>> REPLACE\n</edit>`;
  assert.equal(one(file("n.py", "```python\nn = 1\n```\n")), "n = 1\n");
  assert.equal(one(file("n.md", "```\na\n```\ntext\n```\nb\n```\n")), "```\na\n```\ntext\n```\nb\n```\n");
  assert.equal(one(file("empty.py", "")), "");
  assert.equal(one(edit("  y\n", "  z\n")), "x\n  z\nx\n");
  assert.equal(one(edit("  y\n", "")), "x\nx\n");
  assert.equal(one(edit("  y\n", "  z\n").replaceAll("edit", "file").replace(">>>>>>> REPLACE\n", "")), "x\n  z\nx\n");
  assert.throws(() => one(edit("y\n", "z\n").replaceAll("edit", "file").replace("a.py", "new.py")), /does not exist/);
  assert.throws(() => one(edit("x\n", "z\n")), /2 times/);
  assert.throws(() => one(file("hidden.py", "n\n")), /had not seen it/);
  assert.throws(() => one('<file path="n.py">\ncut'), /not closed/);
  assert.throws(() => one("no files"), /no file block/);
});

test("R8 the comparison shows added, removed and nearby lines", () => {
  const marks = (a: string, b: string) => diff(a, b).map((l) => (l.kind === "added" ? "+" : l.kind === "removed" ? "-" : " ") + l.text);
  assert.deepEqual(marks("a\nb\nc\n", "a\nx\nc\nd\n"), [" a", "-b", "+x", " c", "+d"]);
  assert.deepEqual(marks("", "a\n"), ["+a"]);
  assert.deepEqual(marks("a\n", ""), ["-a"]);
  assert.deepEqual(marks("a", "a\n"), ["-a", "+a"]);
  const long = Array.from({ length: 50 }, (_, i) => `${i}`);
  const parts = hunks(diff(long.join("\n"), long.map((l) => (l === "5" || l === "40" ? "!" : l)).join("\n")));
  assert.deepEqual(parts.map((p) => p.length), [8, 8]);
});
