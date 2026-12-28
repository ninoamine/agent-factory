import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { existsSync } from "node:fs";
import { mkdir, readFile, writeFile } from "node:fs/promises";
import { join } from "node:path";
import { test, type TestContext } from "node:test";
import { setTimeout as sleep } from "node:timers/promises";
import { capped, clean, excerpt } from "../src/shared/output.ts";
import type { CheckEvent, TryEvent } from "../src/shared/types.ts";
import { setup } from "./setup.ts";

const BODY = "# Lend\n\n## Goal\n\nLend.\n\n## Requirements\n\n- R1 A book that is out cannot be lent.\n";
const TASKS = "# Tasks: Lend\n\n## T1 Store loans\n\n- Covers: R1\n- State: done\n\nKeep loans.\n";
const APP = '<file path="app.js">\nprocess.exit(0)\n</file>';

/** A project with one finished task and these scripts. */
async function ready(t: TestContext, scripts: Record<string, string>, ...answers: string[]) {
  const s = await setup(t, ...answers);
  await s.put("lend", `---\nid: lend\nstatus: approved\n---\n${BODY}`);
  await writeFile(join(s.project, "specs", "lend", "tasks.md"), TASKS);
  for (const [name, text] of Object.entries(scripts)) await writeFile(join(s.project, name), text);
  const run = async (commands: string) => (await s.events("/api/checks/run", { commands })) as unknown as CheckEvent[];
  const build = (body: unknown) => s.events("/api/specs/lend/tasks/1/build", body);
  return { ...s, run, build };
}
const printed = (events: CheckEvent[]) => events.map((e) => (e.type === "output" ? e.text : "")).join("");
const started = (events: CheckEvent[]) => events.flatMap((e) => (e.type === "command" ? [e.command] : []));
const last = (events: CheckEvent[]) => {
  const e = events.at(-1)!;
  assert.equal(e.type, "done", JSON.stringify(events));
  return e as Extract<CheckEvent, { type: "done" }>;
};
async function until(ok: () => boolean | Promise<boolean>, what: string) {
  for (let i = 0; i < 100; i++) {
    if (await ok()) return;
    await sleep(100);
  }
  assert.fail(`never happened: ${what}`);
}

test("R1 R3 commands run in order in the project folder, up to the first that fails", async (t) => {
  const { run } = await ready(t, { "ok.js": "console.log(require('fs').existsSync('ok.js'))", "bad.js": "console.error('no such table'); process.exit(3)" });
  const events = await run("node ok.js\n\n  node bad.js \nnode ok.js");
  assert.deepEqual(started(events), ["node ok.js", "node bad.js"]);
  assert.match(printed(events), /true[\s\S]*no such table/);
  assert.deepEqual([last(events).ok, last(events).code], [false, 3]);
  assert.equal(last(await run("node ok.js")).ok, true);
  assert.equal(last(await run("this-program-does-not-exist-here")).ok, false);
});

test("R2 commands are remembered outside the project, next to the connection", async (t) => {
  const { call, run, dir, project } = await ready(t, { "ok.js": "" });
  assert.equal((await call("GET", "/api/checks")).data.commands, "");
  assert.equal((await call("POST", "/api/checks/run", { commands: " \n " })).status, 400);
  await run("node ok.js\n\nnode ok.js");
  assert.equal((await call("GET", "/api/checks")).data.commands, "node ok.js\nnode ok.js");
  const saved = JSON.parse(await readFile(join(dir, "home", "settings.json"), "utf8"));
  assert.deepEqual(saved.checks, { [project]: "node ok.js\nnode ok.js" });
  assert.equal(saved.connection.model, "practice-model");
});

test("R5 only one run at a time, and leaving the page ends everything it started", async (t) => {
  // The command starts a second process, which would go on by itself.
  const child = "setInterval(() => require('fs').writeFileSync('beat', String(Date.now())), 50)";
  const { long, project, call, run } = await ready(t, { "child.js": child, "parent.js": "require('child_process').spawn(process.execPath, ['child.js'], { stdio: 'inherit' }); setInterval(() => {}, 1000)" });
  const stop = new AbortController();
  const going = long("/api/checks/run", { commands: "node parent.js" }, stop.signal);
  await until(() => existsSync(join(project, "beat")), "the second process starts");
  assert.equal((await call("POST", "/api/checks/run", { commands: "node child.js" })).status, 409);
  stop.abort();
  await going;
  const beat = () => readFile(join(project, "beat"), "utf8");
  await until(async () => {
    const before = await beat();
    await sleep(300);
    return before !== "" && before === (await beat());
  }, "the second process ends");
  assert.equal(last(await run("node -v")).ok, true); // it waits for the stopped one
});

test("R4 terminal codes are removed and redrawn lines keep their last state", () => {
  assert.equal(clean("\x1b[31mred\x1b[0m\r\n10%\r50%\r100%\ndone\x1b]0;title\x07\x1b[2K\n"), "red\n100%\ndone\n");
  const long = capped("start\n" + "x\n".repeat(5_000) + "end\n", 1_000);
  assert.ok(long.length <= 1_000 && long.startsWith("start\n") && long.endsWith("end\n") && long.includes("[some lines left out]"));
});

test("R8 the telling line is kept wherever it is", () => {
  const noise = (n: number) => Array.from({ length: n }, (_, i) => `#${i} sha256:abc extracting layer ${i} of the image`).join("\n");
  const cause = `3.043 ERROR: Could not find a version that satisfies the requirement books==3.2.9 (from versions: ${"3.2.10, ".repeat(200)}3.3.0)`;
  const cut = excerpt(`${noise(900)}\nRUN pip install\n${cause}\n${noise(900)}\nexit status 1`, 8_000);
  assert.ok(cut.length < 8_600, String(cut.length));
  assert.ok(cut.includes("requirement books==3.2.9") && cut.includes("3.3.0)\n") && cut.includes("RUN pip install") && cut.endsWith("exit status 1") && cut.startsWith("#0 "));
  const repeated = excerpt(`${"error 12 again\n".repeat(3_000)}the real error: disk\n${noise(500)}`, 4_000);
  assert.ok(repeated.includes("the real error: disk"));
  assert.equal(excerpt("short", 100), "short");
  assert.ok(excerpt("y".repeat(50_000), 1_000).length < 1_000);
});

test("R7 R9 R12 a failure reaches the model without a note, with the commands", async (t) => {
  const { build, call, run, model, project } = await ready(t, { "app.js": "process.exit(1)\n" }, APP);
  assert.equal((await call("POST", "/api/specs/lend/tasks/1/build", {})).status, 400);
  await run("node app.js");
  const events = await build({ failure: "$ node app.js\n[exit code: 1]" });
  const changes = events.flatMap((e) => (e.type === "changes" ? e.changes : []));
  assert.equal(changes[0]!.after, "process.exit(0)\n");
  assert.equal(await readFile(join(project, "app.js"), "utf8"), "process.exit(1)\n");
  await build({ failure: "$ node app.js\n[exit code: 1]", note: "keep it short", changes });
  for (const prompt of model.prompts) {
    assert.match(prompt, /<failed_checks>\n\$ node app\.js/);
    assert.match(prompt, /<commands_the_person_checks_the_project_with>\nnode app\.js/);
    assert.match(prompt, /Never delete, skip or weaken a test/);
  }
});

test("R10 the model can say that the person has to act", async (t) => {
  const says = "The settings are missing.\n\n<for_the_person>\nCopy `.env.example` to `.env`.\n</for_the_person>";
  const { build, model } = await ready(t, { "app.js": "1\n" }, says);
  const advice = (events: TryEvent[]) => events.flatMap((e) => (e.type === "advice" ? [e.text] : []));
  assert.deepEqual(advice(await build({ failure: "env file .env not found" })), ["Copy `.env.example` to `.env`."]);
  assert.equal(model.prompts.length, 1);
  // Without a failure it is not a way out of building.
  assert.deepEqual(advice(await build({ note: "do it" })), []);
  // With files, the files count.
  model.answers = [`${says}\n${APP}`];
  assert.deepEqual(advice(await build({ failure: "x" })), []);
});

test("what the checks install is not sent to the model, even without a .gitignore", async (t) => {
  const { build, project } = await ready(t, { "app.js": "1\n" }, APP);
  execFileSync("git", ["init", "-q"], { cwd: project });
  for (const dir of ["node_modules/a", ".venv/lib", "src/__pycache__"]) {
    await mkdir(join(project, dir), { recursive: true });
    await writeFile(join(project, dir, "x.py"), "x\n");
  }
  const read = (await build({ note: "x" })).flatMap((e) => (e.type === "read" ? e.files : []));
  assert.deepEqual(read, ["app.js"]);
});
