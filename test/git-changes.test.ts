import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { chmod, mkdir, readFile, rm, unlink, writeFile } from "node:fs/promises";
import { dirname, join } from "node:path";
import { test, type TestContext } from "node:test";
import { messagesIn } from "../src/server/git.ts";
import type { FileChange, ProjectChanges } from "../src/shared/types.ts";
import { setup } from "./setup.ts";

const SPEC = "---\nid: lend\nstatus: approved\n---\n# Lend\n\n## Goal\n\nLend.\n\n## Requirements\n\n- R1 A loan is stored.\n";
const TASKS = "---\nspec: x\n---\n# Tasks: Lend\n\n## T1 Store loans\n\n- Covers: R1\n- State: to do\n\nKeep loans.\n\n## T2 List loans\n\n- Covers: R1\n- State: to do\n\nList.\n";
const TRY = 'git add -A && (git diff --cached --quiet || git commit -q -m "Try it")';
const LINES = ["one", "two", "three", "four", "five", "six", "seven", "eight", "nine"];
const text = (...changed: [number, string][]) => LINES.map((l, i) => changed.find(([n]) => n === i)?.[1] ?? l).join("\n") + "\n";
type Changes = Extract<ProjectChanges, { repository: true }>;

/** A project with two tasks and these files. With git, all of it is in a first commit. */
async function ready(t: TestContext, files: Record<string, string>, repository = true) {
  const s = await setup(t, "");
  const git = (...args: string[]) => execFileSync("git", args, { cwd: s.project, encoding: "utf8", stdio: ["ignore", "pipe", "pipe"] }).trim();
  const write = async (path: string, content: string) => {
    await mkdir(dirname(join(s.project, path)), { recursive: true });
    await writeFile(join(s.project, path), content);
  };
  const read = async (path: string) => (await readFile(join(s.project, path), "utf8")).replaceAll("\r\n", "\n");
  await s.put("lend", SPEC);
  await write("specs/lend/tasks.md", TASKS);
  for (const [path, content] of Object.entries(files)) await write(path, content);
  if (repository) {
    git("init", "-q", "-b", "work");
    for (const [name, value] of [["user.name", "Test"], ["user.email", "test@example.com"], ["commit.gpgsign", "false"], ["core.autocrlf", "false"]]) git("config", name!, value!);
    git("add", "-A");
    git("commit", "-q", "-m", "Start");
  }
  const task = (n: number, action: string) => `/api/specs/lend/tasks/${n}/${action}`;
  const accept = async (n: number, ...changes: FileChange[]) => assert.equal((await s.call("POST", task(n, "accept"), { changes })).status, 200);
  const undo = async (n: number) => {
    const shown = await s.call("GET", task(n, "undo"));
    return shown.status === 200 ? s.call("POST", task(n, "undo"), shown.data) : shown;
  };
  const changes = async () => (await s.call("GET", "/api/changes")).data as Changes;
  const commit = async (message: string, paths: string[]) => s.call("POST", "/api/commit", { message, paths, version: (await changes()).version });
  const check = () => s.events("/api/checks/run", { commands: TRY });
  const log = () => git("log", "--format=%s").split("\n");
  return { ...s, git, write, read, task, accept, undo, changes, commit, check, log };
}
const paths = (c: Changes) => c.files.map((f) => `${f.kind} ${f.path}`);

test("R1 the branch, the last commit and every changed file are shown", async (t) => {
  const { changes, write, project } = await ready(t, { "a.txt": "a\n", "b.txt": "b\n", ".gitignore": "*.log\n" });
  await write("a.txt", "A\n");
  await rm(join(project, "b.txt"));
  await write("né w.txt", "n\n");
  await write("x.log", "x\n");
  await writeFile(join(project, "p.bin"), Buffer.from([1, 0, 2]));
  const now = await changes();
  assert.deepEqual([now.branch, now.last!.message, now.tries], ["work", "Start", []]);
  assert.deepEqual(paths(now), ["changed a.txt", "deleted b.txt", "added né w.txt", "added p.bin"]);
  assert.deepEqual([now.files[0]!.before, now.files[0]!.after, now.files[1]!.after, now.files[3]!.shown], ["a\n", "A\n", null, false]);
});

test("R3 no repository, no branch and a merge are said, and nothing can be committed", async (t) => {
  const none = await ready(t, {}, false);
  assert.equal((await none.call("GET", "/api/changes")).data.repository, false);
  assert.equal((await none.commit("x", ["a"])).status, 409);

  const { changes, commit, git, write, log } = await ready(t, { "a.txt": "a\n" });
  git("checkout", "-q", "-b", "other");
  await write("a.txt", "b\n");
  git("commit", "-qam", "Other");
  git("checkout", "-q", "work");
  await write("a.txt", "c\n");
  git("commit", "-qam", "Work");
  assert.throws(() => git("merge", "other"));
  assert.equal((await changes()).busy, "a merge");
  assert.match((await commit("x", ["a.txt"])).data.error, /Finish a merge first/);
  git("merge", "--abort");
  git("checkout", "-q", "--detach");
  await write("a.txt", "d\n");
  assert.equal((await changes()).branch, null);
  assert.equal((await commit("x", ["a.txt"])).status, 409);
  assert.deepEqual(log(), ["Work", "Start"]);
});

test("R2 R8 R9 R10 the commits of the checks become one, with only the selected files", async (t) => {
  const { accept, check, changes, commit, git, write, read, log, task, call } = await ready(t, { "a.txt": text(), "old.txt": "o\n", "mine.txt": "m\n" });
  await accept(1, { path: "a.txt", before: text(), after: text([0, "ONE"]) }, { path: "new.txt", before: null, after: "n\n" }, { path: "old.txt", before: "o\n", after: null });
  await write("mine.txt", "my own work\n");
  await check();
  await accept(1, { path: "new.txt", before: "n\n", after: "n2\n" });
  await check();
  await write("late.txt", "not in any commit\n");
  assert.deepEqual(log(), ["Try it", "Try it", "Start"]);
  const now = await changes();
  assert.deepEqual([now.last!.message, now.tries.length], ["Start", 2]);
  assert.deepEqual(paths(now), ["changed a.txt", "added late.txt", "changed mine.txt", "added new.txt", "deleted old.txt", "changed specs/lend/tasks.md"]);
  const own = (await call("GET", task(1, "files"))).data.paths as string[];
  assert.deepEqual(own.sort(), ["a.txt", "new.txt", "old.txt"]);

  const made = await commit("T1: Store loans", [...own, "specs/lend/tasks.md"]);
  assert.equal(made.status, 200, JSON.stringify(made.data));
  assert.deepEqual(log(), ["T1: Store loans", "Start"]);
  assert.deepEqual(git("show", "--format=", "--name-status", "HEAD").split("\n"), ["M\ta.txt", "A\tnew.txt", "D\told.txt", "M\tspecs/lend/tasks.md"]);
  assert.equal(git("show", "HEAD:new.txt"), "n2");
  assert.deepEqual(paths(await changes()), ["added late.txt", "changed mine.txt"]);
  assert.equal(await read("mine.txt"), "my own work\n");
  assert.equal(git("diff", "--name-only", "HEAD"), "mine.txt");
});

test("R2 R11 only commits of the checks that no remote has are combined", async (t) => {
  const { check, changes, commit, git, write, log, dir } = await ready(t, { "a.txt": "a\n" });
  await write("a.txt", "b\n");
  git("commit", "-qam", "Try it"); // by hand, before any check: not known as temporary
  await check();
  assert.equal((await changes()).tries.length, 0);
  await write("a.txt", "c\n");
  await check();
  git("init", "-q", "--bare", join(dir, "remote"));
  git("remote", "add", "origin", join(dir, "remote"));
  git("push", "-q", "origin", "work");
  await write("a.txt", "d\n");
  await check();
  assert.equal((await changes()).tries.length, 1);
  assert.equal((await commit("Clean", ["a.txt"])).status, 200);
  assert.deepEqual(log(), ["Clean", "Try it", "Try it", "Start"]);
  git("push", "-q", "origin", "work"); // no force needed
  await write("a.txt", "e\n");
  await check();
  await write("a.txt", "f\n");
  git("commit", "-qam", "Mine"); // on top of a temporary one, which then stays
  assert.deepEqual([(await changes()).tries.length, (await changes()).last!.message], [0, "Mine"]);
});

test("R9 nothing is committed when something changed since it was shown", async (t) => {
  const { changes, call, write, log } = await ready(t, { "a.txt": "a\n" });
  await write("a.txt", "b\n");
  const { version } = await changes();
  await write("a.txt", "c\n");
  assert.equal((await call("POST", "/api/commit", { message: "x", paths: ["a.txt"], version })).status, 409);
  assert.deepEqual(log(), ["Start"]);
});

test("R12 a new secret file is not committed, even when the checks had committed it", async (t) => {
  const { changes, check, commit, git, write, read } = await ready(t, { "a.txt": "a\n" });
  await write("a.txt", "b\n");
  await write(".env", "KEY=1\n");
  await check();
  const env = (await changes()).files.find((f) => f.path === ".env")!;
  assert.deepEqual([env.secret, env.after], [true, null]);
  assert.equal((await commit("x", ["a.txt", ".env"])).status, 400);
  assert.equal((await commit("x", ["a.txt"])).status, 200);
  assert.equal(git("ls-tree", "--name-only", "HEAD").includes(".env"), false);
  assert.equal(await read(".env"), "KEY=1\n");
});

test("R13 a hook can refuse, and the branch stays where it was", async (t) => {
  const { check, commit, git, project, write, log } = await ready(t, { "a.txt": "a\n" });
  await write("a.txt", "b\n");
  await check();
  await write("new.txt", "n\n");
  const hook = join(project, ".git", "hooks", "pre-commit");
  await mkdir(dirname(hook), { recursive: true });
  await writeFile(hook, "#!/bin/sh\necho 'a line is too long' >&2\nexit 1\n");
  await chmod(hook, 0o755);
  const before = git("rev-parse", "HEAD");
  const refused = await commit("x", ["a.txt", "new.txt"]);
  assert.equal(refused.status, 409);
  assert.match(refused.data.error, /refused the commit[\s\S]*a line is too long/);
  assert.equal(git("rev-parse", "HEAD"), before);
  await unlink(hook);
  assert.equal((await commit("x", ["a.txt", "new.txt"])).status, 200);
  assert.deepEqual(log(), ["x", "Start"]);
});

test("R4 R5 R6 undo takes a task and its corrections out, and keeps what others changed", async (t) => {
  const { accept, undo, check, read, write, call, log } = await ready(t, { "a.txt": text(), "gone.txt": "g\n" });
  await accept(1, { path: "a.txt", before: text(), after: text([0, "ONE"]) }, { path: "dir/new.txt", before: null, after: "n\n" }, { path: "gone.txt", before: "g\n", after: null });
  await write("a.txt", text([0, "ONE"], [4, "mine"]));
  await accept(1, { path: "a.txt", before: text([0, "ONE"], [4, "mine"]), after: text([0, "ONE!"], [4, "mine"]) }, { path: "dir/new.txt", before: "n\n", after: "n2\n" });
  await accept(2, { path: "a.txt", before: text([0, "ONE!"], [4, "mine"]), after: text([0, "ONE!"], [4, "mine"], [8, "NINE"]) });
  await check();
  const undone = await undo(1);
  assert.equal(undone.status, 200, JSON.stringify(undone.data));
  assert.match(undone.data.body, /T1[\s\S]*State: to do[\s\S]*T2[\s\S]*State: done/);
  assert.equal(await read("a.txt"), text([4, "mine"], [8, "NINE"]));
  assert.equal(await read("gone.txt"), "g\n");
  await assert.rejects(read("dir/new.txt"));
  assert.deepEqual(log(), ["Try it", "Start"]);
  assert.match((await call("GET", "/api/specs/lend/tasks/1/undo")).data.error, /built before/); // it is used up
});

test("R5 undo writes nothing when a later change is in the same place", async (t) => {
  const { accept, undo, read, call, task, write } = await ready(t, { "a.txt": text(), "b.txt": "b\n" }, false);
  await accept(1, { path: "a.txt", before: text(), after: text([0, "ONE"]) }, { path: "b.txt", before: "b\n", after: "B\n" });
  await accept(2, { path: "a.txt", before: text([0, "ONE"]), after: text([0, "UNO"]) });
  const refused = await undo(1);
  assert.deepEqual([refused.status, /a\.txt changed again after T1/.test(refused.data.error)], [409, true]);
  assert.equal(await read("b.txt"), "B\n");
  assert.equal((await undo(2)).status, 200);
  const shown = (await call("GET", task(1, "undo"))).data;
  await write("b.txt", "changed meanwhile\n");
  assert.equal((await call("POST", task(1, "undo"), shown)).status, 409);
  await write("b.txt", "B\n");
  assert.equal((await undo(1)).status, 200);
  assert.deepEqual([await read("a.txt"), await read("b.txt")], [text(), "b\n"]);
});

test("temporary commits with nothing left in them can be removed", async (t) => {
  const { accept, undo, check, commit, changes, log } = await ready(t, { "a.txt": "a\n" });
  await accept(1, { path: "a.txt", before: "a\n", after: "b\n" });
  await check();
  await undo(1);
  assert.deepEqual([(await changes()).files, (await changes()).tries.length], [[], 1]);
  assert.equal((await commit("", [])).status, 200);
  assert.deepEqual(log(), ["Start"]);
});

test("a project that is one folder of a repository, and one without a commit", async (t) => {
  const { changes, commit, git, project, write, dir } = await ready(t, {}, false);
  execFileSync("git", ["init", "-q", "-b", "work"], { cwd: dir });
  git("config", "user.name", "Test");
  git("config", "user.email", "test@example.com");
  await writeFile(join(dir, "outside.txt"), "o\n");
  await write("a.txt", "a\n");
  assert.ok(project.startsWith(dir));
  const now = await changes();
  assert.deepEqual([now.last, paths(now).includes("added a.txt"), paths(now).some((p) => p.includes("outside"))], [null, true, false]);
  const made = await commit("First", ["a.txt"]);
  assert.equal(made.status, 200, JSON.stringify(made.data));
  assert.equal(git("ls-tree", "-r", "--name-only", "--full-tree", "HEAD"), "library/a.txt");
  await write("a.txt", "b\n");
  assert.deepEqual((await changes()).files.find((f) => f.path === "a.txt")!.before, "a\n");
});

test("the messages of the check commands are found", () => {
  assert.deepEqual([...messagesIn(`${TRY}\ngit commit -am 'two words'\ngit commit --message=three\nnpm test -m "no"\ngit commit --amend`)], ["Try it", "two words", "three"]);
});
