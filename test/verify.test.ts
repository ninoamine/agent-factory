import assert from "node:assert/strict";
import { mkdir, readdir, readFile, writeFile } from "node:fs/promises";
import { dirname, join } from "node:path";
import { test, type TestContext } from "node:test";
import { readVerdict } from "../src/server/verify.ts";
import { notInstalled } from "../src/shared/output.ts";
import { allMet, metOf } from "../src/shared/progress.ts";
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

test("R4 R6 saying that nothing is missing is not something missing", async (t) => {
  const read = (no: string, answer = MET) => readVerdict(`- no: ${no}\n${answer}`, TEXTS);
  for (const no of ["none found.", "none found", "* none found.", "no part of R5 is missing.", "None.", "**none**", "`none`", "N/A", "Nothing is missing.", "nothing else is missing from this requirement", "(none)", "No missing parts found", "no gaps", "no differences were found", "No part of the requirement is missing"]) {
    assert.deepEqual([read(no).result, read(no).missing], ["met", []], no);
  }
  for (const no of ["nothing refuses a book that is out", "none of the buttons has an outline", "no part of R5 is there", "no part of R5 was found", "no message is shown", "no items found is not shown", "nothing is missing, but the label is wrong", "none found in the page", "no missing name is refused", "no error"]) {
    assert.deepEqual([read(no).result, read(no).missing], ["not met", [no]], no);
  }
  // "Not met" stays, unless the model itself says that nothing is missing: then it is asked once more, and never becomes met by itself.
  const unmet = MET.replace("Verdict: met", "Verdict: not met");
  assert.equal(readVerdict(unmet, TEXTS).result, "not met");
  assert.equal(read("none found", unmet).result, "unclear");
  assert.equal(read("none found", `- no: no test\n${unmet}`).result, "not met");
  const { verify, model } = await ready(t, `- no: none\n${unmet}`, `- no: none\n${unmet}`, `- no: none\n${unmet}`, UNMET);
  assert.deepEqual(verdicts(await verify([1, 2])).map((v) => v.result), ["unclear", "not met"]);
  assert.equal(model.prompts.length, 4);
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

const TASKS = (first: string, second: string) => `# Tasks: Lend\n\n## T1 Days\n\n- Covers: R1\n- State: ${first}\n\nx\n\n## T2 Refuse\n\n- Covers: R2\n- State: ${second}\n\ny\n`;

/** The status in the file, which has to be the one in the list. */
async function followed(t: TestContext) {
  const s = await ready(t);
  const file = join(s.project, "specs", "lend", "spec.md");
  const text = () => readFile(file, "utf8");
  return {
    ...s,
    text,
    status: async () => {
      const shown = (await s.call("GET", "/api/specs")).data.specs[0] as SpecSummary;
      assert.equal(/^status: (.*)$/m.exec(await text())![1], shown.status);
      assert.equal(shown.behind, false);
      return shown.status;
    },
    settle: async (met: boolean) => (await s.call("POST", "/api/specs/lend/settle", { met })).data.status as string,
    split: async (body: string) => {
      const { version } = (await s.call("GET", "/api/specs/lend/tasks")).data;
      const { status, data } = await s.call("PUT", "/api/specs/lend/tasks", { body, version });
      assert.equal(status, 200, JSON.stringify(data));
    },
    accept: async (n: number, before: string | null, after: string) =>
      assert.equal((await s.call("POST", `/api/specs/lend/tasks/${n}/accept`, { changes: [{ path: `${n}.txt`, before, after }] })).status, 200),
  };
}

test("R12 R16 the status in spec.md follows the tasks and the verdicts, both ways", async (t) => {
  const { call, status, settle, split, accept, text } = await followed(t);
  assert.equal(await settle(true), "approved"); // no tasks yet
  await split(TASKS("to do", "to do"));
  await accept(1, null, "a\n");
  assert.equal(await settle(true), "approved"); // T2 is still to do
  assert.equal(await status(), "approved");
  await accept(2, null, "b\n");
  assert.equal(await status(), "implemented");
  assert.equal(await settle(true), "done");
  assert.equal(await status(), "done");
  assert.equal(await text(), SPEC.replace("approved", "done")); // nothing else changed
  assert.equal(await settle(false), "implemented"); // a verdict that is not met
  await settle(true);
  await accept(2, "b\n", "c\n"); // a correction
  assert.equal(await status(), "implemented");
  await settle(true);
  const { changes } = (await call("GET", "/api/specs/lend/tasks/2/undo")).data;
  assert.equal((await call("POST", "/api/specs/lend/tasks/2/undo", { changes })).status, 200);
  assert.notEqual(await status(), "done");
});

test("R12 R16 a new task or a changed spec takes done back, and a draft stays a draft", async (t) => {
  const { call, status, settle, split } = await followed(t);
  await split(TASKS("done", "done"));
  assert.equal(await settle(true), "done");
  await split(`${TASKS("done", "done")}\n## T3 More\n\n- Covers: R2\n- State: to do\n\nz\n`);
  assert.equal(await status(), "approved");
  await split(TASKS("done", "done"));
  await settle(true);
  const save = async (body: string, to: string) => {
    const { version } = (await call("GET", "/api/specs/lend")).data;
    assert.equal((await call("PUT", "/api/specs/lend", { body, status: to, version })).status, 200);
  };
  const { body } = (await call("GET", "/api/specs/lend")).data;
  await save(body, "draft");
  assert.equal(await settle(true), "draft");
  assert.equal(await status(), "draft");
  await save(body, "approved"); // the same text, so its tasks still stand
  assert.equal(await status(), "implemented");
  await save(body.replace("21 days", "14 days"), "approved");
  assert.equal(await status(), "approved");
});

test("R16 a file that is behind is found and brought up to date, with its other lines as they were", async (t) => {
  const { call, put, settle, split, status, text } = await followed(t);
  await split(TASKS("done", "done"));
  const old = SPEC.replace("status: approved", 'status: "approved"\nowner: desk   # status: open').replaceAll("\n", "\r\n");
  await put("lend", old);
  const listed = (await call("GET", "/api/specs")).data.specs[0] as SpecSummary;
  assert.deepEqual([listed.status, listed.behind], ["implemented", true]);
  assert.equal(await settle(true), "done");
  assert.equal(await text(), old.replace('"approved"', "done"));
  await put("lend", SPEC.replace("approved", "done").replace("21 days", "14 days")); // changed by hand
  assert.equal(((await call("GET", "/api/specs")).data.specs[0] as SpecSummary).status, "approved");
  await settle(false);
  assert.equal(await status(), "approved");
});

test("R16 a status the app wrote is not a change made outside the page", async (t) => {
  const { call, put, settle, split } = await followed(t);
  await split(TASKS("done", "done"));
  await put("lend", SPEC);
  const { body, version } = (await call("GET", "/api/specs/lend")).data;
  await settle(true);
  assert.equal((await call("PUT", "/api/specs/lend", { body: `${body}\nMore.\n`, status: "draft", version })).status, 200);
  assert.equal((await call("PUT", "/api/specs/lend", { body, status: "draft", version })).status, 409);
});

test("R12 only verdicts for the requirement as it is now count", () => {
  const numbered = [{ number: 1, text: "A loan lasts 21 days." }, { number: 2, text: "A book that is out cannot be lent." }];
  const verdict = (number: number, more: Partial<Verdict> = {}): Verdict => ({ number, requirement: numbered[number - 1]!.text, code: "", result: "met", why: "", missing: [], quotes: [], ...more });
  const met = { 1: verdict(1), 2: verdict(2) };
  assert.deepEqual([metOf(numbered, {}), allMet(numbered, {}), allMet([], {})], [0, false, false]);
  assert.deepEqual([metOf(numbered, met), allMet(numbered, met)], [2, true]);
  assert.equal(allMet(numbered, { ...met, 2: verdict(2, { byPerson: true }) }), true);
  for (const more of [{ result: "unclear" }, { outdated: true }, { requirement: "Another text." }] as Partial<Verdict>[]) assert.equal(metOf(numbered, { ...met, 2: verdict(2, more) }), 1);
});
