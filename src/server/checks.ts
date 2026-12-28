import { type ChildProcess, spawn, spawnSync } from "node:child_process";
import { setTimeout } from "node:timers/promises";
import type { CheckEvent } from "../shared/types.ts";
import { UserError } from "./errors.ts";

/** How long commands may take to end by themselves after Stop. Docker gives its containers 10 seconds. */
const GRACE = 12_000;
const windows = process.platform === "win32";

/** Ends a command and everything it started (R5). */
function end(child: ChildProcess, signal: NodeJS.Signals): void {
  if (child.pid === undefined) return;
  if (windows) {
    if (child.exitCode === null) spawnSync("taskkill", ["/pid", String(child.pid), "/t", "/f"], { stdio: "ignore", windowsHide: true });
    return;
  }
  try {
    process.kill(-child.pid, signal); // the group it leads
  } catch {
    // nothing of it is left
  }
}

/** Whether anything a command started is still there. */
function alive(child: ChildProcess): boolean {
  if (windows || child.pid === undefined) return false;
  try {
    process.kill(-child.pid, 0);
    return true;
  } catch {
    return false;
  }
}

type Emit = (e: CheckEvent) => Promise<void> | void;

/** Runs the project's own commands, one run at a time. */
export class Checks {
  readonly project: string;
  private current: { stop: AbortSignal; whole: Promise<void> } | null = null;
  private readonly children = new Set<ChildProcess>();

  constructor(project: string) {
    this.project = project;
  }

  /** Refuses a second run at the same time. One that was stopped may still be ending: the next run waits for it. */
  free(): void {
    if (this.current && !this.current.stop.aborted) throw new UserError(409, "Checks are already running, maybe in another tab. Stop them there first.");
  }

  /** Runs the commands in order up to the first that fails (R1). */
  async run(commands: string[], stop: AbortSignal, emit: Emit): Promise<void> {
    while (this.current) {
      this.free();
      await this.ended();
    }
    const started = performance.now();
    const work = async () => {
      let code: number | null = 0;
      for (const command of commands) {
        if (stop.aborted) return;
        emit({ type: "command", command });
        code = await this.one(command, stop, (text) => emit({ type: "output", text }));
        if (code !== 0) break;
      }
      emit({ type: "done", ok: code === 0, code, seconds: (performance.now() - started) / 1000 });
    };
    const kill = () => {
      for (const child of this.children) end(child, "SIGKILL");
    };
    process.once("exit", kill);
    const whole = async () => {
      try {
        await work();
      } finally {
        for (const until = Date.now() + GRACE; stop.aborted && Date.now() < until && [...this.children].some(alive); ) await setTimeout(100);
        kill(); // what a command left in the background
        process.off("exit", kill);
        this.children.clear();
        this.current = null;
      }
    };
    this.current = { stop, whole: Promise.resolve().then(whole) };
    await this.current.whole;
  }

  /** Settles when no command is running any more. */
  async ended(): Promise<void> {
    await this.current?.whole.catch(() => {});
  }

  private one(command: string, stop: AbortSignal, onText: (text: string) => Promise<void> | void): Promise<number | null> {
    return new Promise((resolve, reject) => {
      const child = spawn(command, { shell: true, cwd: this.project, stdio: ["ignore", "pipe", "pipe"], detached: !windows, windowsHide: true });
      this.children.add(child);
      let timer: NodeJS.Timeout | undefined; // for a command that ignores the first signal
      const halt = () => {
        end(child, "SIGTERM");
        timer = globalThis.setTimeout(() => end(child, "SIGKILL"), GRACE);
      };
      const finish = () => {
        clearTimeout(timer);
        stop.removeEventListener("abort", halt);
      };
      stop.addEventListener("abort", halt, { once: true });
      for (const out of [child.stdout, child.stderr]) {
        out.setEncoding("utf8").on("data", (text: string) => {
          const wait = onText(text);
          if (wait) void wait.then(() => out.resume(), () => out.resume());
          if (wait) out.pause();
        });
      }
      child.on("error", (err) => {
        finish();
        reject(new UserError(500, `The command could not be started: ${err.message}`));
      });
      child.on("exit", (code) => {
        // A process left in the background can hold the output open, so do not wait for it for long.
        const late = globalThis.setTimeout(done, 1_000);
        child.on("close", done);
        function done() {
          clearTimeout(late);
          finish();
          resolve(code);
        }
      });
    });
  }
}
