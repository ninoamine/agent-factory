import assert from "node:assert/strict";
import { mkdir, readdir, readFile, writeFile } from "node:fs/promises";
import { dirname, join } from "node:path";
import { test, type TestContext } from "node:test";
import { readVerdict } from "../src/server/verify.ts";
import { notInstalled } from "../src/shared/output.ts";
import { progress } from "../src/shared/progress.ts";
import type { SpecSummary, TryEvent, Verdict } from "../src/shared/types.ts";
import { setup } from "./setup.ts";

const SPEC = "---\nid: lend\nstatus: approved\n---\n# Lend\n\n## Goal\n\nLend.\n\n## Requirements\n\n- R1 A loan lasts 21 days.\n- R2 A book that is out cannot be lent.\n";
const FILES = { "loans.py": "DAYS = 21\n\n\ndef lend(book):\n    return  DAYS\n", "tests/test_loans.py": "def test_days():\n    assert lend('a') == 21\n" };
const TEXTS = new Map(Object.entries(FILES));
const MET = "- yes: lasts 21 days\n\nVerdict: met\nWhy: The length is 21.\nQuotes:\n- loans.py: `DAYS = 21`\n- tests/test_loans.py: `assert lend('a') == 21`";
const UNMET = "- no: nothing refuses a book that is out\n\n**Verdict:** not met\n**Why:** `lend` never looks.\n**Quotes:**\n- `loans.py`: `def lend(book):`";

async function ready(t: TestContext, ...answers: string[]) {
  const s = await setup(t, ...answers);
  await s.put("lend", SPEC);
  for (const [path, text] of Object.entries(FILES)) {
    await mkdir(dirname(join(s.project, path)), { recursive: true });
    await writeFile(join(s.project, path), text);
  }
  return { ...s, verify: (numbers: number[]) => s.events("/api/specs/lend/verify", { numbers }) };
}
const verdicts = (events: TryEvent[]): Verdict[] => events.flatMap((e) => (e.type === "verdict" ? [e.verdict] : []));

test("R1 R2 R3 R10 each requirement is judged in its own request, with quotes from the files", async (t) => {
  const { verify, model, project } = await ready(t, MET, UNMET);
  const events = await verify([1, 2]);
  const [one, two] = verdicts(events);
  assert.deepEqual([one!.number, one!.result, one!.why, one!.requirement], [1, "met", "The length is 21.", "A loan lasts 21 days."]);
  assert.deepEqual(one!.quotes, [
    { path: "loans.py", line: 1, text: "DAYS = 21", test: false },
    { path: "tests/test_loans.py", line: 2, text: "assert lend('a') == 21", test: true },
  ]);
  assert.deepEqual([two!.result, two!.missing, two!.quotes[0]!.line], ["not met", ["nothing refuses a book that is out"], 4]);
  assert.equal(model.prompts.length, 2);
  assert.ok(model.prompts[1]!.trimEnd().endsWith("<requirement_to_check>\nR2 A book that is out cannot be lent.\n</requirement_to_check>"));
  assert.deepEqual(events.map((e) => e.type).filter((x) => x !== "text"), ["verifying", "read", "verdict", "verifying", "read", "verdict", "done"]);
  assert.deepEqual((await readdir(project)).sort(), ["loans.py", "specs", "tests"]);
  assert.deepEqual(await readdir(join(project, "specs", "lend")), ["spec.md"]);
  assert.equal(await readFile(join(project, "loans.py"), "utf8"), FILES["loans.py"]);
});

test("R4 met is not believed without a real quote, or with something missing", () => {
  const read = (answer: string) => readVerdict(answer, TEXTS);
  assert.equal(read(MET.replaceAll("DAYS = 21", "DAYS = 22").replace("== 21", "== 22")).result, "unclear");
  assert.equal(read("Verdict: met\nWhy: It is.").result, "unclear");
  assert.equal(read(`- no: no message\n${MET}`).result, "not met");
  assert.equal(read(`- no: none\n${MET}`).result, "met");
  assert.equal(read("Verdict: partly met\nWhy: Half.").result, "not met");
  assert.equal(read(`${UNMET}\n\nWait.\n\n${MET}`).result, "unclear");
  assert.equal(read("Verdict: cannot tell\nWhy: It shows in use.").result, "unclear");
});

test("R3 quotes are found the way models write them", () => {
  const quote = (line: string) => readVerdict(`Verdict: not met\nWhy: x\nQuotes:\n${line}`, TEXTS).quotes.map((q) => `${q.path}:${q.line}`);
  assert.deepEqual(quote("- loans.py:5: `return DAYS`"), ["loans.py:5"]);
  assert.deepEqual(quote("1. `./loans.py` - return DAYS"), ["loans.py:5"]);
  assert.deepEqual(quote("* **loans.py**: `def lend(book):` takes a book"), ["loans.py:4"]);
  assert.deepEqual(quote("- <loans.py>: `DAYS = 21`"), ["loans.py:1"]);
  assert.deepEqual(quote("- loans.py: `def lend(book): return DAYS`"), ["loans.py:4"]);
  assert.deepEqual(quote("- loans.py: `def lend(book): return 5`"), []);
  assert.deepEqual(quote("- other.py: `DAYS = 21`"), []);
  assert.deepEqual(quote("- loans.py: `)`"), []);
});

test("R6 an answer that cannot be read does not stop the others, a missing model does", async (t) => {
  const { verify, call, model } = await ready(t, "I like it.", "Really.", "Hm.", MET);
  assert.deepEqual(verdicts(await verify([1, 2])).map((v) => v.result), ["unclear", "met"]);
  assert.equal((await call("POST", "/api/specs/lend/verify", { numbers: [9] })).status, 400);
  assert.equal(model.prompts.length, 4); // each unreadable answer is asked for once more
});

test("R6 an answer without an end is cut off", async (t) => {
  const { verify } = await ready(t, `${MET}\n${"Let me check again. ".repeat(1_000)}`);
  const events = await verify([1, 2]);
  assert.deepEqual(verdicts(events).map((v) => v.result), ["met", "met"]);
  assert.equal(events.at(-1)!.type, "done");
});

test("R8 the fingerprint follows the files of the project, not its specs", async (t) => {
  const { call, project, verify } = await ready(t, MET);
  const code = async () => (await call("GET", "/api/specs/lend/verify")).data.code as string;
  const first = await code();
  assert.equal(verdicts(await verify([1]))[0]!.code, first);
  await writeFile(join(project, "specs", "lend", "tasks.md"), "# Tasks\n");
  assert.equal(await code(), first);
  await writeFile(join(project, "loans.py"), "DAYS = 14\n");
  assert.notEqual(await code(), first);
});

test("run-checks R13 a program that is not on this computer is told apart from a failure", () => {
  assert.equal(notInstalled("tool up x", "/bin/sh: 1: tool: not found\n"), "tool");
  assert.equal(notInstalled("CI=1 tool up", "/bin/sh: line 1: tool: command not found\n"), "tool");
  assert.equal(notInstalled("cd a && tool", "sh: tool: command not found"), "tool");
  assert.equal(notInstalled("tool up", "'tool' is not recognized as an internal or external command,\r\noperable program"), "tool");
  assert.equal(notInstalled("npm test", "sh: 1: vitest: not found"), null); // a dependency the project should declare
  assert.equal(notInstalled("tool up", "error: page not found"), null);
});

test("R12 R14 a spec is implemented when its tasks are done, and done when every requirement is met", async (t) => {
  const { call, put } = await ready(t, "");
  const tasks = (first: string, second: string) => `# Tasks: Lend\n\n## T1 Days\n\n- Covers: R1\n- State: ${first}\n\nx\n\n## T2 Refuse\n\n- Covers: R2\n- State: ${second}\n\ny\n`;
  const verdict = (number: number, requirement: string, more: Partial<Verdict> = {}): Verdict => ({ number, requirement, code: "", result: "met", why: "", missing: [], quotes: [], ...more });
  const met = { 1: verdict(1, "A loan lasts 21 days."), 2: verdict(2, "A book that is out cannot be lent.") };
  const list = async () => (await call("GET", "/api/specs")).data.specs[0] as SpecSummary;
  const save = async (body: string) => {
    const { version } = (await call("GET", "/api/specs/lend/tasks")).data;
    assert.equal((await call("PUT", "/api/specs/lend/tasks", { body, version })).status, 200);
  };
  assert.equal(progress(await list(), met).state, "approved"); // no tasks yet
  await save(tasks("done", "to do"));
  assert.equal(progress(await list(), met).state, "approved");
  await save(tasks("done", "done"));
  const built = await list();
  assert.deepEqual(progress(built, {}), { state: "implemented", met: 0 });
  assert.deepEqual(progress(built, met), { state: "done", met: 2 });
  assert.deepEqual(progress(built, { ...met, 2: verdict(2, met[2].requirement, { result: "unclear" }) }), { state: "implemented", met: 1 });
  assert.equal(progress(built, { ...met, 2: verdict(2, met[2].requirement, { byPerson: true }) }).state, "done");
  assert.equal(progress(built, { ...met, 2: verdict(2, met[2].requirement, { outdated: true }) }).state, "implemented");
  assert.equal(progress(built, { ...met, 2: verdict(2, "Another text.") }).state, "implemented");
  await put("lend", SPEC.replace("21 days", "14 days")); // the tasks were made for another text
  assert.deepEqual([(await list()).stale, progress(await list(), met).state], [true, "approved"]);
  await put("lend", SPEC.replace("approved", "draft"));
  assert.equal(progress(await list(), met).state, "draft");
});
