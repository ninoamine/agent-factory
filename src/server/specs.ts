import { createHash } from "node:crypto";
import { mkdir, readdir, readFile, realpath, rename, rm, writeFile } from "node:fs/promises";
import { join, relative, isAbsolute } from "node:path";
import { parseSpec, problems, slug, type SpecStatus } from "../shared/spec.ts";
import type { SpecFile, SpecSummary } from "../shared/types.ts";

/** An error in what was asked, to show as it is. */
export class SpecError extends Error {
  readonly status: number;
  constructor(status: number, message: string) {
    super(message);
    this.status = status;
  }
}

const ID = /^[a-z0-9][a-z0-9._-]{0,79}$/i;
const missing = (err: unknown): boolean => ["ENOENT", "ENOTDIR"].includes((err as NodeJS.ErrnoException).code ?? "");
const fingerprint = (text: string): string => createHash("sha256").update(text).digest("hex").slice(0, 16);

interface Parts {
  /** The header lines, without the dashes. */
  header: string[];
  body: string;
}

function split(text: string): Parts {
  const m = /^\uFEFF?---\r?\n([\s\S]*?)\r?\n---\r?\n?([\s\S]*)$/.exec(text);
  return m ? { header: m[1]!.split(/\r?\n/), body: m[2]!.replaceAll("\r\n", "\n") } : { header: [], body: text.replaceAll("\r\n", "\n") };
}

const statusOf = (header: string[]): SpecStatus => (header.some((l) => /^status:\s*["']?approved["']?\s*$/.test(l)) ? "approved" : "draft");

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

/** Quotes a title only when YAML would misread it. */
const yaml = (s: string): string => (/^[\p{L}\p{N}][^:#]*$/u.test(s) && !/^(true|false|null|yes|no|on|off|[\d.]+)$/i.test(s) ? s : JSON.stringify(s));

/** The specs of one project: specs/<id>/spec.md. */
export class Specs {
  readonly project: string;

  constructor(project: string) {
    this.project = project;
  }

  /** The file of a spec, refusing any name or link that leads out of the project (R11). */
  private async file(id: string): Promise<string> {
    if (!ID.test(id)) throw new SpecError(400, "That is not the name of a spec.");
    const root = await realpath(this.project);
    for (const path of ["specs", join("specs", id), join("specs", id, "spec.md")]) {
      let real: string;
      try {
        real = await realpath(join(root, path));
      } catch (err) {
        if (missing(err)) break;
        throw err;
      }
      const rel = relative(root, real);
      if (rel.startsWith("..") || isAbsolute(rel)) throw new SpecError(400, `${path} is a link to a place outside the project.`);
    }
    return join(root, "specs", id, "spec.md");
  }

  private async raw(id: string): Promise<string | null> {
    try {
      return await readFile(await this.file(id), "utf8");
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
          return {
            id,
            title: spec.title || id,
            status: statusOf(header),
            requirements: spec.requirements.length,
            questions: spec.questions.length,
            ...(!spec.title && spec.requirements.length === 0 && { problem: "This file has no title and no requirements." }),
          };
        } catch (err) {
          return { id, title: id, status: "draft", requirements: 0, questions: 0, problem: (err as Error).message };
        }
      }),
    );
    return all.filter((s) => s !== null).sort((a, b) => a.title.localeCompare(b.title));
  }

  async read(id: string): Promise<SpecFile> {
    const text = await this.raw(id);
    if (text === null) throw new SpecError(404, `There is no spec named "${id}" in this project.`);
    const { header, body } = split(text);
    return { id, status: statusOf(header), body: body.replace(/^\n+/, ""), version: fingerprint(text) };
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
    if (text === null) throw new SpecError(409, `specs/${id}/spec.md no longer exists. Copy your text if you need it.`);
    if (fingerprint(text) !== version) throw new SpecError(409, `specs/${id}/spec.md changed outside this page since you opened it. Nothing was saved.`);
    return this.write(id, body, status, split(text).header);
  }

  private async write(id: string, body: string, status: SpecStatus, header: string[]): Promise<SpecFile> {
    const spec = parseSpec(body);
    if (!spec.title) throw new SpecError(400, 'The spec needs a title: a first line that starts with "# ".');
    if (status === "approved") {
      const found = problems(spec);
      if (found.length > 0) throw new SpecError(400, `This spec cannot be approved yet. ${found.join(" ")}`);
    }
    const file = await this.file(id);
    const lines = setFields(header, { id, title: yaml(spec.title), status });
    const text = `---\n${lines.join("\n")}\n---\n${body.trim()}\n`;
    await mkdir(join(file, ".."), { recursive: true });
    const temp = `${file}.${process.pid}.tmp`;
    try {
      await writeFile(temp, text);
      await rename(temp, file);
    } catch (err) {
      await rm(temp, { force: true });
      throw err;
    }
    return this.read(id);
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
