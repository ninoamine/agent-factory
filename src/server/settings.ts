import { chmod, mkdir, readFile, rename, rm, writeFile } from "node:fs/promises";
import { homedir } from "node:os";
import { join } from "node:path";
import type { Api } from "../shared/providers.ts";
import type { Connection, Slot } from "../shared/types.ts";

export interface StoredConnection {
  api: Api;
  baseUrl: string;
  model: string;
  contextLength?: number;
  apiKey?: string;
}

export function settingsDir(env: NodeJS.ProcessEnv = process.env): string {
  return env.AGENT_FACTORY_HOME || join(homedir(), ".agent-factory");
}

/** The connection as the browser may see it: without the key. */
export function publicConnection(c: StoredConnection): Connection {
  const { apiKey, ...rest } = c;
  return { ...rest, hasKey: Boolean(apiKey) };
}

/** Where each model is kept. The first name is from when there was one model. */
const NAMES = { thinking: "connection", coding: "coding", thinkingBackup: "thinkingBackup", codingBackup: "codingBackup" } as const;
type Kept = Partial<Record<(typeof NAMES)[Slot], Partial<StoredConnection>>>;

/** Reads and writes settings.json, the only file this app owns. */
export class Settings {
  readonly path: string;

  constructor(dir: string) {
    this.path = join(dir, "settings.json");
  }

  private async read(): Promise<Kept & { checks?: Record<string, unknown>; temporary?: Record<string, unknown> }> {
    let text: string;
    try {
      text = await readFile(this.path, "utf8");
    } catch (err) {
      if ((err as NodeJS.ErrnoException).code === "ENOENT") return {};
      throw err;
    }
    let data: unknown;
    try {
      data = JSON.parse(text);
    } catch {
      throw new Error(`${this.path} is not valid JSON. Fix it, or delete it and connect again.`);
    }
    return typeof data === "object" && data !== null ? data : {};
  }

  async connection(slot: Slot = "thinking"): Promise<StoredConnection | null> {
    const c = (await this.read())[NAMES[slot]];
    if (!c || typeof c.baseUrl !== "string" || typeof c.model !== "string") return null;
    return {
      api: c.api === "anthropic" ? "anthropic" : "openai",
      baseUrl: c.baseUrl,
      model: c.model,
      ...(typeof c.contextLength === "number" && { contextLength: c.contextLength }),
      ...(typeof c.apiKey === "string" && c.apiKey && { apiKey: c.apiKey }),
    };
  }

  async saveConnection(connection: StoredConnection, slot: Slot = "thinking"): Promise<void> {
    await this.save({ ...(await this.read()), [NAMES[slot]]: connection });
  }

  /** Without a coding model, the thinking model builds the tasks, with its own backup. */
  async forget(slot: Exclude<Slot, "thinking">): Promise<void> {
    const data = await this.read();
    delete data[slot];
    if (slot === "coding") delete data.codingBackup;
    await this.save(data);
  }

  /** The commands that check a project, one per line (R2 of run-checks). */
  async checks(project: string): Promise<string> {
    const saved = (await this.read()).checks;
    const commands = saved && Object.hasOwn(saved, project) ? saved[project] : "";
    return typeof commands === "string" ? commands : "";
  }

  async saveChecks(project: string, commands: string): Promise<void> {
    const data = await this.read();
    await this.save({ ...data, checks: { ...data.checks, [project]: commands } });
  }

  /** Commits that the checks of a project made, to be combined later (R2 of git-changes). */
  async temporary(project: string): Promise<Set<string>> {
    const saved = (await this.read()).temporary;
    const list = saved && Object.hasOwn(saved, project) ? saved[project] : [];
    return new Set(Array.isArray(list) ? list.filter((h) => typeof h === "string") : []);
  }

  async addTemporary(project: string, hashes: string[]): Promise<void> {
    if (hashes.length === 0) return;
    const all = [...(await this.temporary(project)), ...hashes].slice(-200);
    const data = await this.read();
    await this.save({ ...data, temporary: { ...data.temporary, [project]: all } });
  }

  private async save(data: object): Promise<void> {
    const dir = join(this.path, "..");
    await mkdir(dir, { recursive: true });
    const temp = `${this.path}.${process.pid}.tmp`;
    try {
      await writeFile(temp, JSON.stringify(data, null, 2) + "\n", { mode: 0o600 });
      await chmod(temp, 0o600);
      await rename(temp, this.path);
    } catch (err) {
      await rm(temp, { force: true });
      throw err;
    }
  }
}
