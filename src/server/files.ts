import { execFile } from "node:child_process";
import { lstat, mkdir, readdir, readFile, realpath, rm, writeFile } from "node:fs/promises";
import { dirname, isAbsolute, join, relative, sep } from "node:path";
import { promisify } from "node:util";
import type { FileChange } from "../shared/types.ts";
import { UserError } from "./errors.ts";

const MAX_FILE = 100_000;
const MAX_FILES = 5_000;
/** Folders that hold installed or generated files, for projects without git. */
const SKIPPED = new Set(["node_modules", "bower_components", "venv", "env", "__pycache__", "dist", "build", "target", "out", "vendor", "coverage"]);
/** Installed or cached files, which git lists too while a project has no .gitignore for them. */
const INSTALLED = /(^|\/)(node_modules|bower_components|\.?venv|__pycache__|\.(tox|nox|mypy_cache|pytest_cache|ruff_cache|gradle|terraform))\//;
/** Long, generated, and of no use to a model. */
const LOCKS = /(^|\/)(package-lock\.json|npm-shrinkwrap\.json|yarn\.lock|pnpm-lock\.yaml|bun\.lockb?|poetry\.lock|uv\.lock|Pipfile\.lock|Cargo\.lock|composer\.lock|Gemfile\.lock|go\.sum)$/;

/** Names that usually hold secrets. An example file is fine: it exists to be shared. */
export function secret(path: string): boolean {
  const name = path.split("/").at(-1)!.toLowerCase();
  if (/^\.env(\..+)?$/.test(name)) return !/\.(example|sample|template|dist)$/.test(name);
  return /\.(pem|key|p12|pfx|jks|keystore|kdbx)$/.test(name) || /^(id_(rsa|dsa|ecdsa|ed25519)|\.netrc|_netrc|\.npmrc|\.pypirc|\.htpasswd|\.git-credentials|credentials|credentials\.json|secrets?\.(json|ya?ml|toml))$/.test(name);
}

/** The path as this app writes it, or an error when nothing there may be touched (R11). */
export function safePath(input: string): string {
  const path = input.trim().replaceAll("\\", "/").replace(/^(\.\/)+/, "");
  const refuse = (why: string): never => {
    throw new UserError(400, `${input.trim() || "An empty path"} ${why}`);
  };
  const parts = path.split("/");
  if (!path || path.length > 300 || /[\0-\x1f:*?"<>|]/.test(path) || path.startsWith("/") || parts.some((p) => p === "" || p === "." || p === ".." || /[. ]$/.test(p))) {
    refuse("is not a file inside the project.");
  }
  const lower = parts.map((p) => p.toLowerCase());
  if (lower.some((p) => p === ".git" || p === "git~1")) refuse("belongs to git.");
  if (lower[0] === "specs") refuse("is in the specs folder, which only you change.");
  if (secret(path)) refuse("usually holds secrets, so the model may not touch it.");
  return path;
}

const unix = (text: string): string => text.replaceAll("\r\n", "\n");

/** The files of one project, as far as the model may see and change them. */
export class ProjectFiles {
  readonly root: string;

  constructor(root: string) {
    this.root = root;
  }

  /** Names of the files a model may be told about (R7). */
  async list(): Promise<string[]> {
    const names = (await this.fromGit()) ?? (await this.walk());
    return names
      .filter((p) => {
        try {
          return safePath(p) === p && !LOCKS.test(p) && !INSTALLED.test(p);
        } catch {
          return false;
        }
      })
      .sort()
      .slice(0, MAX_FILES);
  }

  private async fromGit(): Promise<string[] | null> {
    try {
      const { stdout } = await promisify(execFile)("git", ["ls-files", "--cached", "--others", "--exclude-standard", "-z"], { cwd: this.root, maxBuffer: 64 << 20 });
      return [...new Set(stdout.split("\0").filter(Boolean))];
    } catch {
      return null; // no git, or not a repository
    }
  }

  private async walk(): Promise<string[]> {
    const found: string[] = [];
    const visit = async (dir: string): Promise<void> => {
      for (const e of await readdir(join(this.root, dir), { withFileTypes: true })) {
        if (found.length >= MAX_FILES) return;
        const path = dir ? `${dir}/${e.name}` : e.name;
        if (e.isFile()) found.push(path);
        else if (e.isDirectory() && !SKIPPED.has(e.name) && (!e.name.startsWith(".") || e.name === ".github")) await visit(path);
      }
    };
    await visit("");
    return found;
  }

  /** The place of a file on disk, refusing links (R11). */
  private async locate(path: string): Promise<string> {
    const root = await realpath(this.root);
    const full = join(root, ...safePath(path).split("/"));
    for (let at = full; at !== root; at = dirname(at)) {
      const info = await lstat(at).catch(() => null);
      if (info?.isSymbolicLink()) throw new UserError(400, `${path} goes through a link, so it is left alone.`);
      if (info && at !== full && !info.isDirectory()) throw new UserError(400, `${path} cannot be created: ${relative(root, at)} is a file.`);
      if (info && at === full && !info.isFile()) throw new UserError(400, `${path} is not a file.`);
    }
    const rel = relative(root, full);
    if (rel.startsWith(`..${sep}`) || isAbsolute(rel)) throw new UserError(400, `${path} is not a file inside the project.`);
    return full;
  }

  /** The text of a file with plain line breaks. null: no such file. undefined: not text, or too large. */
  async read(path: string): Promise<string | null | undefined> {
    const full = await this.locate(path);
    const info = await lstat(full).catch(() => null);
    if (!info) return null;
    if (info.size > MAX_FILE) return undefined;
    const data = await readFile(full);
    if (data.includes(0)) return undefined;
    const text = data.toString("utf8");
    return Buffer.from(text, "utf8").equals(data) ? unix(text) : undefined;
  }

  /** The text of every file the model may see. */
  async texts(): Promise<Map<string, string>> {
    const texts = new Map<string, string>();
    for (const path of await this.list()) {
      const text = await this.read(path).catch(() => undefined); // a link or a deleted file
      if (typeof text === "string") texts.set(path, text);
    }
    return texts;
  }

  /** Writes every change, or none when one of the files is not what the proposal was made from (R10). */
  async apply(changes: FileChange[]): Promise<void> {
    const todo: { full: string; after: string | null; original: string | null }[] = [];
    const seen = new Set<string>();
    for (const c of changes) {
      if (seen.has(c.path)) throw new UserError(400, `${c.path} is there twice.`);
      seen.add(c.path);
      const full = await this.locate(c.path);
      if ((await this.read(c.path)) !== c.before) {
        throw new UserError(409, `${c.path} changed on disk since this proposal was made. Nothing was written. Build the task again.`);
      }
      const original = c.before === null ? null : await readFile(full, "utf8");
      const after = c.after !== null && original?.includes("\r\n") ? c.after.replaceAll("\n", "\r\n") : c.after;
      todo.push({ full, after, original });
    }
    const finished: typeof todo = [];
    try {
      for (const t of todo) {
        finished.push(t);
        await put(t.full, t.after);
      }
    } catch (err) {
      for (const t of finished.reverse()) await put(t.full, t.original).catch(() => {});
      throw new UserError(500, `The files could not be written, so the ones already changed were put back. ${(err as Error).message}`);
    }
  }
}

async function put(full: string, text: string | null): Promise<void> {
  if (text === null) return rm(full, { force: true });
  await mkdir(dirname(full), { recursive: true });
  await writeFile(full, text);
}
