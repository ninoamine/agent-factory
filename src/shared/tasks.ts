import { unwrap, type Spec } from "./spec.ts";

/** The tasks of a spec: specs/<id>/tasks.md. One "## T1 Title" heading for each. Used on both sides. */

export interface Task {
  number: number;
  title: string;
  /** Numbers of the requirements it builds. */
  covers: number[];
  done: boolean;
  text: string;
}

const HEADING = /^#{2,4}\s+\**(?:task\s+)?T?[- ]?(\d+)\**\s*(?:[:.)–—-]+\**)?\s*(.*?)\**\s*#*$/i;
const FIELD = /^\s*(?:[-*+]\s+)?\**(covers|requirements|state|status)\**\s*:\**\s*(.*)$/i;

export function parseTasks(body: string): Task[] {
  const tasks: Task[] = [];
  let fence = false;
  let started = false; // the fields come before the text
  for (const line of body.replaceAll("\r\n", "\n").split("\n")) {
    const heading = fence ? null : HEADING.exec(line);
    if (/^\s*```/.test(line)) fence = !fence;
    const task = tasks.at(-1);
    if (heading) {
      tasks.push({ number: Number(heading[1]), title: heading[2]!.replace(/^\*+|\*+$/g, "").trim(), covers: [], done: false, text: "" });
      started = false;
      continue;
    }
    if (!task) continue;
    const field = started ? null : FIELD.exec(line);
    if (field && /^s/i.test(field[1]!)) task.done = /^done\b/i.test(field[2]!);
    else if (field) task.covers = covered(field[2]!);
    else {
      if (line.trim()) started = true;
      task.text += `${line}\n`;
    }
  }
  for (const t of tasks) t.text = t.text.trim();
  return tasks;
}

/** "R1, R3-R5" gives 1, 3, 4, 5. */
function covered(list: string): number[] {
  const found = new Set<number>();
  for (const m of list.matchAll(/R(\d+)(?:\s*(?:-|–|to|through)\s*R?(\d+))?/gi)) {
    const [from, to] = [Number(m[1]), Number(m[2] ?? m[1])];
    for (let n = from; n <= Math.min(to, from + 100); n++) found.add(n);
  }
  return [...found].sort((a, b) => a - b);
}

export function formatTasks(title: string, tasks: Task[]): string {
  const parts = tasks.map((t) => `## T${t.number} ${t.title}\n\n- Covers: ${t.covers.map((n) => `R${n}`).join(", ") || "none"}\n- State: ${t.done ? "done" : "to do"}\n\n${t.text}`.trimEnd());
  return [`# Tasks: ${title}`, ...parts].join("\n\n") + "\n";
}

/** Marks one task done, or to do, and leaves every other line as it is. */
export function mark(body: string, number: number, done: boolean): string {
  const state = `- State: ${done ? "done" : "to do"}`;
  const lines = body.split("\n");
  const start = lines.findIndex((l) => Number(HEADING.exec(l)?.[1]) === number);
  if (start < 0) return body;
  for (let i = start + 1; i < lines.length && !HEADING.test(lines[i]!); i++) {
    if (/^s/i.test(FIELD.exec(lines[i]!)?.[1] ?? "")) {
      lines[i] = state;
      return lines.join("\n");
    }
  }
  lines.splice(start + 1, 0, "", state);
  return lines.join("\n");
}

/** Reads a model's list of tasks, or null when it is not one. Tasks that are done stay exactly as they were (R3). */
export function readTasks(answer: string, spec: Spec, before: Task[] = []): string | null {
  const done = before.filter((t) => t.done);
  const fixed = new Set(done.map((t) => t.number));
  const real = new Set(spec.requirements.map((r) => r.number));
  const drafted = parseTasks(unwrap(answer)).filter((t) => t.title && !fixed.has(t.number));
  if (drafted.length === 0 && done.length === 0) return null;
  let last = Math.max(0, ...before.map((t) => t.number), ...drafted.map((t) => t.number));
  const used = new Set(fixed);
  const tasks = drafted.map((t) => {
    const number = used.has(t.number) ? ++last : t.number;
    used.add(number);
    return { ...t, number, done: false, covers: t.covers.filter((n) => real.has(n)) };
  });
  return formatTasks(spec.title, [...done, ...tasks]);
}

/** Requirements that no task covers (R2). */
export function uncovered(spec: Spec, tasks: Task[]): number[] {
  const all = new Set(tasks.flatMap((t) => t.covers));
  return spec.requirements.flatMap((r) => (r.number !== undefined && !all.has(r.number) ? [r.number] : []));
}

export function taskProblems(tasks: Task[]): string[] {
  const found: string[] = [];
  if (tasks.length === 0) found.push('There is no task: each one starts with a line like "## T1 Title".');
  const seen = new Set<number>();
  for (const { number, title } of tasks) {
    if (seen.has(number)) found.push(`T${number} is used twice.`);
    seen.add(number);
    if (!title) found.push(`T${number} has no title.`);
  }
  return found;
}
