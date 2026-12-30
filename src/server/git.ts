import { spawn } from "node:child_process";
import { createHash } from "node:crypto";
import { existsSync } from "node:fs";
import { lstat, readFile } from "node:fs/promises";
import { join, resolve } from "node:path";
import type { ChangedFile, Commit, ProjectChanges } from "../shared/types.ts";
import { UserError } from "./errors.ts";
import { secret } from "./files.ts";

const MAX_TEXT = 200_000;
const MAX_FILES = 300;
/** Hooks can take long: they often run a linter or tests. */
const COMMIT_TIME = 5 * 60_000;

interface Result {
  code: number | null;
  out: Buffer;
  err: string;
}

/** Runs git in a folder. File names given to it are taken literally. */
function run(cwd: string, args: string[], input = "", timeout = 60_000): Promise<Result> {
  return new Promise((done, fail) => {
    const env = { ...process.env, LC_ALL: "C", GIT_LITERAL_PATHSPECS: "1", GIT_OPTIONAL_LOCKS: "0", GIT_TERMINAL_PROMPT: "0", GIT_EDITOR: "true" };
    const child = spawn("git", args, { cwd, env, stdio: ["pipe", "pipe", "pipe"], timeout, windowsHide: true });
    const out: Buffer[] = [];
    let err = "";
    child.stdout.on("data", (b: Buffer) => out.push(b));
    child.stderr.setEncoding("utf8").on("data", (s: string) => (err += s));
    child.stdin.on("error", () => {}); // git may end without reading it all
    child.on("error", (e: NodeJS.ErrnoException) => fail(new UserError(409, e.code === "ENOENT" ? "git is not installed on this computer, or not in the PATH of the terminal that started agent-factory." : e.message)));
    child.on("close", (code) => done({ code, out: Buffer.concat(out), err }));
    child.stdin.end(input);
  });
}

/** The messages that the check commands commit with: git commit -m "Try it". */
export function messagesIn(commands: string): Set<string> {
  const found = new Set<string>();
  for (const part of commands.split(/\n|&&|\|\||;/)) {
    if (!/\bgit\b.*\bcommit\b/.test(part)) continue;
    for (const m of part.matchAll(/\s(?:-[a-z]*m|--message)[ =]?\s*(?:"([^"]*)"|'([^']*)'|([^\s"'()]+))/g)) found.add((m[1] ?? m[2] ?? m[3])!.trim());
  }
  return found;
}

const names = (out: Buffer): string[] => out.toString("utf8").split("\0").filter(Boolean);
const plain = (text: string): string => text.replaceAll("\r\n", "\n");

function textOf(data: Buffer): string | undefined {
  if (data.length > MAX_TEXT || data.includes(0)) return undefined;
  const text = data.toString("utf8");
  return Buffer.from(text, "utf8").equals(data) ? plain(text) : undefined;
}

/** The git repository a project is in. The project can be one folder of it. */
export class Git {
  readonly project: string;
  private committing = false;

  constructor(project: string) {
    this.project = project;
  }

  private async git(args: string[], input?: string): Promise<Buffer> {
    const r = await run(this.project, args, input);
    if (r.code !== 0) throw new UserError(409, `git ${args[0]} failed: ${r.err.trim() || `exit code ${r.code}`}`);
    return r.out;
  }

  private async line(args: string[]): Promise<string | null> {
    const r = await run(this.project, args);
    return r.code === 0 ? r.out.toString("utf8").trim() || null : null;
  }

  private async isRepository(): Promise<boolean> {
    const r = await run(this.project, ["rev-parse", "--is-inside-work-tree"]);
    if (r.code === 0) return r.out.toString().trim() === "true";
    if (/not a git repository/i.test(r.err)) return false;
    throw new UserError(409, `git cannot read this repository: ${r.err.trim()}`);
  }

  /** The branch and its last commit, to compare after the checks ran. null: no repository, or no branch. */
  async place(): Promise<{ branch: string; head: string } | null> {
    try {
      const branch = await this.line(["symbolic-ref", "--quiet", "HEAD"]);
      const head = await this.line(["rev-parse", "--verify", "--quiet", "HEAD"]);
      return branch && head ? { branch, head } : null;
    } catch {
      return null; // no git
    }
  }

  /** Commits made since then on the same branch, with one of these messages (R2). */
  async madeSince(then: { branch: string; head: string } | null, messages: Set<string>): Promise<string[]> {
    if (!then || messages.size === 0) return [];
    const now = await this.place();
    if (now?.branch !== then.branch || now.head === then.head) return [];
    if ((await run(this.project, ["merge-base", "--is-ancestor", then.head, now.head])).code !== 0) return []; // rewritten
    return (await this.log(`${then.head}..${now.head}`)).filter((c) => messages.has(c.message)).map((c) => c.hash);
  }

  private async log(range: string, ...more: string[]): Promise<(Commit & { parents: string[] })[]> {
    const out = await this.git(["log", "-z", "--format=%H%x1f%P%x1f%B", range, ...more, "--"]);
    return names(out).map((entry) => {
      const [hash, parents, message] = entry.split("\x1f") as [string, string, string];
      return { hash: hash.trim(), message: message.trim(), parents: parents.split(" ").filter(Boolean) };
    });
  }

  /** What is going on that a commit would disturb. */
  private async busy(): Promise<string | undefined> {
    const dir = await this.line(["rev-parse", "--git-dir"]);
    const here = (name: string) => existsSync(join(resolve(this.project, dir ?? ".git"), name));
    if (here("MERGE_HEAD")) return "a merge";
    if (here("rebase-merge") || here("rebase-apply")) return "a rebase";
    if (here("CHERRY_PICK_HEAD")) return "a cherry-pick";
    if (here("REVERT_HEAD")) return "a revert";
    return undefined;
  }

  /** What changed since the last commit that is not temporary (R1, R2). */
  async changes(temporary: ReadonlySet<string>): Promise<ProjectChanges> {
    if (!(await this.isRepository())) return { repository: false };
    const branch = await this.line(["symbolic-ref", "--quiet", "--short", "HEAD"]);
    const busy = await this.busy();
    let base = await this.line(["rev-parse", "--verify", "--quiet", "HEAD"]);
    const head = base;
    const tries: Commit[] = [];
    let last: Commit | null = null;
    if (base) {
      // Only commits that no remote has, from the newest back (R11).
      const local = new Set((await this.log("HEAD", "--not", "--remotes", "--max-count=200").catch(() => [])).map((c) => c.hash));
      for (const c of await this.log("HEAD", "--first-parent", "--max-count=200")) {
        if (!busy && branch && temporary.has(c.hash) && local.has(c.hash) && c.parents.length === 1) {
          tries.push({ hash: c.hash, message: c.message });
          base = c.parents[0]!;
          continue;
        }
        last = { hash: c.hash, message: c.message };
        break;
      }
    }
    const from = base ?? (await this.git(["hash-object", "-t", "tree", "--stdin"])).toString().trim(); // the empty tree
    const tracked = names(await this.git(["diff", "--name-only", "--no-renames", "--no-ext-diff", "--relative", "-z", from, "--", "."]));
    const added = names(await this.git(["ls-files", "--others", "--exclude-standard", "-z", "--", "."]));
    const inBase = new Set(tracked.length > 0 ? names(await this.git(["ls-tree", "-r", "--name-only", "-z", from, "--", "."])) : []);
    // A file that is only in the index is on neither side, so it is no change.
    const all = [...new Set([...tracked, ...added])].sort();
    const files: ChangedFile[] = [];
    const hash = createHash("sha256").update(`${branch}\0${head}\0${from}\0`);
    for (const path of all) {
      const full = join(this.project, path);
      const info = await lstat(full).catch(() => null);
      const exists = info !== null && (info.isFile() || info.isSymbolicLink());
      if (!exists && !inBase.has(path)) continue;
      hash.update(`${path}\0${info?.mode ?? ""}\0`);
      const kind = !inBase.has(path) ? "added" : !exists ? "deleted" : "changed";
      const file: ChangedFile = { path, kind, before: null, after: null, shown: false, secret: kind === "added" && secret(path) };
      files.push(file);
      const now = info?.isFile() ? await readFile(full) : Buffer.alloc(0);
      hash.update(createHash("sha256").update(now).digest());
      if (file.secret || files.length > MAX_FILES || (exists && !info.isFile())) continue;
      const before = kind === "added" ? "" : textOf(await this.git(["cat-file", "blob", `${from}:./${path}`]).catch(() => Buffer.from([0])));
      const after = exists ? textOf(now) : "";
      if (before === undefined || after === undefined) continue;
      Object.assign(file, { shown: true, before: kind === "added" ? null : before, after: kind === "deleted" ? null : after });
    }
    return { repository: true, branch, ...(busy && { busy }), last, tries, files, version: hash.digest("hex").slice(0, 16) };
  }

  /** Makes one commit of these files, in the place of the temporary ones (R9, R10). Without files, it only takes the temporary ones away. */
  async commit(message: string, paths: string[], version: string, temporary: ReadonlySet<string>): Promise<Commit | null> {
    if (this.committing) throw new UserError(409, "A commit is already being made.");
    this.committing = true;
    try {
      const now = await this.changes(temporary);
      if (!now.repository) throw new UserError(409, "This project is not in a git repository.");
      if (now.busy) throw new UserError(409, `Finish ${now.busy} first.`);
      if (!now.branch) throw new UserError(409, "The repository is on no branch. Switch to a branch first.");
      if (now.version !== version) throw new UserError(409, "The project changed since this page was loaded. Nothing was committed. Look at the changes again.");
      const files = new Map(now.files.map((f) => [f.path, f]));
      for (const path of paths) {
        const file = files.get(path);
        if (!file) throw new UserError(400, `${path} did not change.`);
        if (file.secret) throw new UserError(400, `${path} usually holds secrets, so it is not committed. Add it to .gitignore.`);
      }
      if (paths.length > 0 && !message) throw new UserError(400, "Write a message for the commit.");
      if (paths.length === 0 && (now.tries.length === 0 || now.files.length > 0)) throw new UserError(400, "Select a file to commit.");

      const old = now.tries[0]?.hash;
      if (old) await this.move(now.last!.hash, old);
      if (paths.length === 0) return null;
      const list = `${paths.join("\0")}\0`;
      const from = ["--pathspec-from-file=-", "--pathspec-file-nul"];
      const added = paths.filter((p) => files.get(p)!.kind === "added");
      if (added.length > 0) await this.back(old, now.last?.hash, () => this.git(["add", "--force", ...from], `${added.join("\0")}\0`));
      const r = await run(this.project, ["commit", "--quiet", "--only", "--cleanup=whitespace", "-m", message, ...from], list, COMMIT_TIME);
      if (r.code !== 0) {
        if (old) await this.move(old, now.last!.hash);
        else if (added.length > 0 && now.last) await run(this.project, ["reset", "--quiet", ...from], `${added.join("\0")}\0`);
        const said = `${r.out.toString("utf8")}\n${r.err}`.trim().slice(-3_000);
        throw new UserError(409, `git refused the commit, so nothing was committed.${r.code === null ? " It took too long." : ""}\n${said}`);
      }
      const [made] = await this.log("HEAD", "--max-count=1");
      return { hash: made!.hash, message: made!.message };
    } finally {
      this.committing = false;
    }
  }

  /** Moves the branch and leaves the files and what is staged alone. Fails when the branch is not where it is thought to be. */
  private async move(to: string, from: string): Promise<void> {
    await this.git(["update-ref", "-m", "agent-factory: combine temporary commits", "HEAD", to, from]);
  }

  private async back(old: string | undefined, last: string | undefined, work: () => Promise<unknown>): Promise<void> {
    try {
      await work();
    } catch (err) {
      if (old && last) await this.move(old, last);
      throw err;
    }
  }
}

/** Takes one change out of a text that changed further, or null when the two cannot be told apart (R5 of git-changes). */
export async function takeOut(now: string, after: string, before: string, dir: string, write: (name: string, text: string) => Promise<string>): Promise<string | null> {
  const files = [await write("now", now), await write("after", after), await write("before", before)];
  const r = await run(dir, ["merge-file", "-p", "--quiet", ...files]);
  return r.code === 0 ? r.out.toString("utf8") : null;
}
