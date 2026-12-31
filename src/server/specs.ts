import { createHash } from "node:crypto";
import { mkdir, readdir, readFile, realpath, rename, rm, writeFile } from "node:fs/promises";
import { join, relative, isAbsolute } from "node:path";
import { statusFor } from "../shared/progress.ts";
import { parseSpec, problems, slug, type SpecStatus } from "../shared/spec.ts";
import { mark, parseTasks, taskProblems } from "../shared/tasks.ts";
import type { SpecFile, SpecSummary, TasksFile } from "../shared/types.ts";
import { UserError } from "./errors.ts";

const ID = /^[a-z0-9][a-z0-9._-]{0,79}$/i;
const missing = (err: unknown): boolean => ["ENOENT", "ENOTDIR"].includes((err as NodeJS.ErrnoException).code ?? "");
const fingerprint = (text: string): string => createHash("sha256").update(text).digest("hex").slice(0, 16);

type FileName = "spec.md" | "tasks.md";

interface Parts {
  /** The header lines, without the dashes. */
  header: string[];
  body: string;
}

function split(text: string): Parts {
  const m = /^\uFEFF?---\r?\n([\s\S]*?)\r?\n---\r?\n?([\s\S]*)$/.exec(text);
  return m ? { header: m[1]!.split(/\r?\n/), body: m[2]!.replaceAll("\r\n", "\n") } : { header: [], body: text.replaceAll("\r\n", "\n") };
}

const STATUS = /^status:\s*["']?(approved|implemented|done)["']?\s*$/;
const statusOf = (header: string[]): SpecStatus => header.map((l) => STATUS.exec(l)?.[1] as SpecStatus | undefined).find(Boolean) ?? "draft";

/** The same text with another status, and not one other character changed. */
function withStatus(text: string, status: SpecStatus): string {
  const end = /^\uFEFF?---\r?\n[\s\S]*?\r?\n---/.exec(text)?.[0].length ?? 0;
  return text.slice(0, end).replace(/^status:[^\r\n]*/m, `status: ${status}`) + text.slice(end);
}

/** Tells apart the texts a person could have opened. The app moves the status of an approved spec on by itself, so that does not count. */
const versionOf = (text: string): string => fingerprint(statusOf(split(text).header) === "draft" ? text : withStatus(text, "approved"));

/** Replaces the fields this app owns and leaves every other line where it was (R11). */
function setFields(header: string[], fields: Record<string, string>): string[] {
  const lines = [...header];
  for (const [name, value] of Object.entries(fields)) {
    const line = `${name}: ${value}`;
    const at = lines.findIndex((l) => l.startsWith(`${name}:`));
    if (at < 0) lines.push(line);
    else lines[at] = line;
  }
  return lines;
}

/** Whether tasks with this header were made for another text of the spec. */
function isStale(header: string[], spec: string): boolean {
  const from = header.map((l) => /^spec:\s*(\S+)/.exec(l)?.[1]).find(Boolean);
  return from !== undefined && from !== fingerprint(spec);
}

/** Quotes a title only when YAML would misread it. */
const yaml = (s: string): string => (/^[\p{L}\p{N}][^:#]*$/u.test(s) && !/^(true|false|null|yes|no|on|off|[\d.]+)$/i.test(s) ? s : JSON.stringify(s));

let writes = 0;
async function replaceFile(file: string, text: string): Promise<void> {
  const temp = `${file}.${process.pid}.${++writes}.tmp`; // two pages may write the same file at once
  try {
    await writeFile(temp, text);
    await rename(temp, file);
  } catch (err) {
    await rm(temp, { force: true });
    throw err;
  }
}

/** The specs of one project: specs/<id>/spec.md. */
export class Specs {
  readonly project: string;

  constructor(project: string) {
    this.project = project;
  }

  /** The file of a spec, refusing any name or link that leads out of the project (R11). */
  private async file(id: string, name: FileName = "spec.md"): Promise<string> {
    if (!ID.test(id)) throw new UserError(400, "That is not the name of a spec.");
    const root = await realpath(this.project);
    for (const path of ["specs", join("specs", id), join("specs", id, name)]) {
      let real: string;
      try {
        real = await realpath(join(root, path));
      } catch (err) {
        if (missing(err)) break;
        throw err;
      }
      const rel = relative(root, real);
      if (rel.startsWith("..") || isAbsolute(rel)) throw new UserError(400, `${path} is a link to a place outside the project.`);
    }
    return join(root, "specs", id, name);
  }

  private async raw(id: string, name?: FileName): Promise<string | null> {
    try {
      return await readFile(await this.file(id, name), "utf8");
    } catch (err) {
      if (missing(err)) return null;
      throw err;
    }
  }

  async list(): Promise<SpecSummary[]> {
    let entries;
    try {
      entries = await readdir(join(this.project, "specs"), { withFileTypes: true });
    } catch (err) {
      if (missing(err)) return [];
      throw err;
    }
    const all = await Promise.all(
      entries.filter((e) => !e.isFile() && ID.test(e.name)).map(async ({ name: id }): Promise<SpecSummary | null> => {
        try {
          const text = await this.raw(id);
          if (text === null) return null;
          const { header, body } = split(text);
          const spec = parseSpec(body);
          const built = split((await this.raw(id, "tasks.md")) ?? "");
          const tasks = parseTasks(built.body);
          const stale = isStale(built.header, body.replace(/^\n+/, ""));
          const status = statusFor(statusOf(header), tasks, stale);
          return {
            id,
            title: spec.title || id,
            status,
            requirements: spec.requirements.length,
            questions: spec.questions.length,
            tasks: tasks.length,
            done: tasks.filter((t) => t.done).length,
            stale,
            behind: status !== statusOf(header),
            numbered: spec.requirements.flatMap(({ number, text }) => (number === undefined ? [] : [{ number, text }])),
            ...(!spec.title && spec.requirements.length === 0 && { problem: "This file has no title and no requirements." }),
          };
        } catch (err) {
          return { id, title: id, status: "draft", requirements: 0, questions: 0, tasks: 0, done: 0, stale: false, behind: false, numbered: [], problem: (err as Error).message };
        }
      }),
    );
    return all.filter((s) => s !== null).sort((a, b) => a.title.localeCompare(b.title));
  }

  async read(id: string): Promise<SpecFile> {
    const text = await this.raw(id);
    if (text === null) throw new UserError(404, `There is no spec named "${id}" in this project.`);
    const { header, body } = split(text);
    return { id, status: statusOf(header), body: body.replace(/^\n+/, ""), version: versionOf(text) };
  }

  /** Saves a new spec under a free name made from its title. */
  async create(body: string, status: SpecStatus): Promise<SpecFile> {
    const base = slug(parseSpec(body).title);
    let id = base;
    for (let n = 2; (await this.raw(id)) !== null; n++) id = `${base}-${n}`;
    return this.write(id, body, status, []);
  }

  /** Saves over the version that was opened, and over no other (R11). */
  async update(id: string, body: string, status: SpecStatus, version: string): Promise<SpecFile> {
    const text = await this.raw(id);
    if (text === null) throw new UserError(409, `specs/${id}/spec.md no longer exists. Copy your text if you need it.`);
    if (versionOf(text) !== version) throw new UserError(409, `specs/${id}/spec.md changed outside this page since you opened it. Nothing was saved.`);
    return this.write(id, body, status, split(text).header);
  }

  private async write(id: string, body: string, status: SpecStatus, header: string[]): Promise<SpecFile> {
    const spec = parseSpec(body);
    if (!spec.title) throw new UserError(400, 'The spec needs a title: a first line that starts with "# ".');
    if (status === "approved") {
      const found = problems(spec);
      if (found.length > 0) throw new UserError(400, `This spec cannot be approved yet. ${found.join(" ")}`);
    }
    await this.put(id, "spec.md", setFields(header, { id, title: yaml(spec.title), status }), body);
    return this.settle(id);
  }

  /** Writes the status that follows from the tasks, and from the verdicts when `met` is given, into the file. */
  async settle(id: string, met?: boolean): Promise<SpecFile> {
    const { spec, body, stale } = await this.tasks(id);
    const status = statusFor(spec.status, parseTasks(body ?? ""), stale, met);
    if (status === spec.status) return spec;
    const file = await this.file(id);
    await replaceFile(file, withStatus(await readFile(file, "utf8"), status));
    return { ...spec, status };
  }

  private async put(id: string, name: FileName, header: string[], body: string): Promise<void> {
    const file = await this.file(id, name);
    await mkdir(join(file, ".."), { recursive: true });
    await replaceFile(file, `---\n${header.join("\n")}\n---\n${body.trim()}\n`);
  }

  async tasks(id: string): Promise<TasksFile> {
    const spec = await this.read(id);
    const text = await this.raw(id, "tasks.md");
    if (text === null) return { spec, body: null, version: null, stale: false };
    const { header, body } = split(text);
    return { spec, body: body.replace(/^\n+/, ""), version: fingerprint(text), stale: isStale(header, spec.body) };
  }

  /** Saves the tasks over the version that was opened, and over no other (R4 of build-tasks). */
  async saveTasks(id: string, body: string, version: string | null): Promise<TasksFile> {
    const now = await this.tasks(id);
    if (now.version !== version) throw new UserError(409, `specs/${id}/tasks.md changed outside this page since you opened it. Nothing was saved.`);
    const found = taskProblems(parseTasks(body));
    if (found.length > 0) throw new UserError(400, found.join(" "));
    await this.writeTasks(id, body, fingerprint(now.spec.body));
    await this.settle(id);
    return this.tasks(id);
  }

  /** Marks a task done, or to do again. Either way its code changed, so the spec has to be verified again. The header stays, so tasks made for an older spec still say so. */
  async markTask(id: string, number: number, done: boolean): Promise<TasksFile> {
    const text = await this.raw(id, "tasks.md");
    if (text === null) throw new UserError(409, `specs/${id}/tasks.md no longer exists.`);
    const { header, body } = split(text);
    await this.put(id, "tasks.md", header, mark(body, number, done));
    await this.settle(id, false);
    return this.tasks(id);
  }

  private async writeTasks(id: string, body: string, spec: string): Promise<void> {
    const text = await this.raw(id, "tasks.md");
    await this.put(id, "tasks.md", setFields(text === null ? [] : split(text).header, { spec }), body);
  }

  /** The start of the project's README, or nothing. */
  async readme(limit: number): Promise<string> {
    const names = await readdir(this.project).catch(() => [] as string[]);
    const name = names.find((n) => /^readme(\.(md|markdown|txt))?$/i.test(n));
    if (!name) return "";
    const root = await realpath(this.project);
    const real = await realpath(join(root, name)).catch(() => null);
    if (!real || relative(root, real).startsWith("..")) return "";
    const text = await readFile(real, "utf8").catch(() => "");
    return text.length > limit ? `${text.slice(0, limit)}\n[cut here]` : text;
  }
}
