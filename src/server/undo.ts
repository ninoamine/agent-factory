import { createHash } from "node:crypto";
import { mkdir, mkdtemp, readFile, realpath, rename, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import type { FileChange } from "../shared/types.ts";
import { UserError } from "./errors.ts";
import type { ProjectFiles } from "./files.ts";
import { takeOut } from "./git.ts";

/** Keeps what each accepted proposal changed, outside the project, to undo a task later (R7 of git-changes). */
export class Undo {
  private readonly home: string;
  private readonly files: ProjectFiles;

  constructor(home: string, files: ProjectFiles) {
    this.home = home;
    this.files = files;
  }

  private async path(id: string, task: number): Promise<string> {
    const project = createHash("sha256").update(await realpath(this.files.root)).digest("hex").slice(0, 16);
    return join(this.home, "undo", project, `${id}-T${task}.json`);
  }

  /** The proposals accepted for a task, the first one first. */
  private async steps(id: string, task: number): Promise<FileChange[][]> {
    try {
      const data = JSON.parse(await readFile(await this.path(id, task), "utf8")) as { steps?: FileChange[][] };
      return Array.isArray(data.steps) ? data.steps : [];
    } catch {
      return [];
    }
  }

  private async save(id: string, task: number, steps: FileChange[][]): Promise<void> {
    const path = await this.path(id, task);
    if (steps.length === 0) return rm(path, { force: true });
    await mkdir(join(path, ".."), { recursive: true });
    await writeFile(`${path}.tmp`, JSON.stringify({ steps }), { mode: 0o600 });
    await rename(`${path}.tmp`, path);
  }

  /** Keeps a step and then does it. A task that starts anew forgets its old steps. */
  async keep(id: string, task: number, changes: FileChange[], anew: boolean, work: () => Promise<void>): Promise<void> {
    const before = await this.steps(id, task);
    await this.save(id, task, [...(anew ? [] : before), changes]);
    try {
      await work();
    } catch (err) {
      await this.save(id, task, before);
      throw err;
    }
  }

  forget(id: string, task: number): Promise<void> {
    return this.save(id, task, []);
  }

  async paths(id: string, task: number): Promise<string[]> {
    return [...new Set((await this.steps(id, task)).flat().map((c) => c.path))];
  }

  /** The changes that put the files back as they were, without what others changed in them since (R4, R5). */
  async changes(id: string, task: number): Promise<FileChange[]> {
    const steps = await this.steps(id, task);
    if (steps.length === 0) throw new UserError(409, `T${task} was built before agent-factory kept what it needs to undo a task. Use git to go back.`);
    const now = new Map<string, string | null>();
    const result = new Map<string, string | null>();
    const dir = await mkdtemp(join(tmpdir(), "agent-factory-"));
    try {
      const write = async (name: string, text: string) => {
        await writeFile(join(dir, name), text);
        return join(dir, name);
      };
      for (const { path, before, after } of steps.toReversed().flat()) {
        if (!result.has(path)) {
          const text = await this.files.read(path);
          if (text === undefined) throw new UserError(409, `${path} is not a text file any more, so T${task} cannot be undone here.`);
          now.set(path, text);
          result.set(path, text);
        }
        const text = result.get(path)!;
        if (text === before) continue; // already back
        if (text === after) result.set(path, before);
        else {
          const merged = text === null || before === null || after === null ? null : await takeOut(text, after, before, dir, write);
          if (merged === null) throw new UserError(409, `${path} changed again after T${task}, in the same place. Undo the later change first. Nothing was changed.`);
          result.set(path, merged);
        }
      }
    } finally {
      await rm(dir, { recursive: true, force: true });
    }
    return [...result].filter(([path, after]) => now.get(path) !== after).map(([path, after]) => ({ path, before: now.get(path)!, after })).sort((a, b) => a.path.localeCompare(b.path));
  }
}
