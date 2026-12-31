import type { FileChange } from "../shared/types.ts";
import { ModelError, UserError } from "./errors.ts";
import { type ProjectFiles, safePath } from "./files.ts";
import { type BuildContext, buildPrompt, pickPrompt } from "./prompts.ts";

/** A reason to send the answer back to the model (R12). */
export class ApplyError extends Error {
  /** A file the model has to see first. */
  readonly needs?: string;
  constructor(message: string, needs?: string) {
    super(message);
    if (needs !== undefined) this.needs = needs;
  }
}

export interface BuildHandlers {
  /** Sends one message and returns the whole answer. */
  ask(prompt: string): Promise<string>;
  onRead(files: string[]): void;
  onRetry(reason: string): void;
}

export type BuildRequest = Omit<BuildContext, "files" | "names" | "problem"> & {
  /** A proposal that is not accepted yet, to continue from (R9). */
  previous: FileChange[];
};

/** The files to show: all when they fit, otherwise these and the ones the model picks from the names. */
export async function choose(texts: ReadonlyMap<string, string>, always: string[], budget: number, pick: (names: string[]) => Promise<string>): Promise<Set<string>> {
  const all = [...texts.keys()].sort();
  const size = (paths: Iterable<string>) => [...paths].reduce((n, p) => n + texts.get(p)!.length + p.length + 30, 0);
  if (size(all) <= budget) return new Set(all);
  const answer = await pick(all.map((p) => `${p} (${texts.get(p)!.length} characters)`).slice(0, 2_000));
  const shown = new Set(always.filter((p) => texts.has(p)));
  for (const line of answer.split("\n")) {
    const path = line.replace(/^[\s\-*\d.)]*`?/, "").replace(/`?(\s*\(.*)?\s*$/, "");
    if (texts.has(path) && size([...shown, path]) <= budget) shown.add(path);
  }
  return shown;
}

/** What the model answers when the person has to act, not the code (R10 of run-checks). */
const FOR_PERSON = /^<for_the_person>\s*([\s\S]*?)\s*<\/for_the_person>[ \t]*$/m;

/** Builds one task: collects the files, asks, reads the answer, and asks once more when it cannot be applied. */
export async function build(project: ProjectFiles, request: BuildRequest, budget: number, h: BuildHandlers): Promise<FileChange[] | { advice: string }> {
  const { previous, ...about } = request;
  const pending = new Map(previous.map((c) => [c.path, c.after]));
  const texts = await project.texts();
  for (const [path, after] of pending) {
    if (after === null) texts.delete(path);
    else texts.set(path, after);
  }
  const all = [...texts.keys()].sort();
  const shown = await choose(texts, [...pending.keys()], budget, (names) => h.ask(pickPrompt(about, names, budget)));

  let problem: string | undefined;
  for (let attempt = 1; ; attempt++) {
    h.onRead([...shown].sort());
    const files = [...shown].sort().map((path) => ({ path, text: texts.get(path)! }));
    const answer = await h.ask(buildPrompt({ ...about, files, names: all.filter((p) => !shown.has(p)), ...(problem && { problem }) }));
    const advice = request.failure ? FOR_PERSON.exec(answer)?.[1] : undefined;
    if (advice && !/^<(file|edit|delete) path=/m.test(answer)) return { advice };
    try {
      const result = readChanges(answer, texts, shown);
      return await compared(project, new Map([...pending, ...result]), (p) => texts.has(p) || pending.has(p));
    } catch (err) {
      if (!(err instanceof ApplyError || err instanceof UserError)) throw err;
      if (attempt === 2) throw new ModelError(`The model's answer could not be applied: ${err.message} Try again, say more about the task, or use a more capable model.`);
      problem = err.message;
      if (err instanceof ApplyError && err.needs && texts.has(err.needs)) shown.add(err.needs);
      h.onRetry(problem);
    }
  }
}

/** Puts the new texts next to what is on disk, and leaves out files that end up the same. */
async function compared(project: ProjectFiles, wanted: Map<string, string | null>, known: (path: string) => boolean): Promise<FileChange[]> {
  const changes: FileChange[] = [];
  for (const [path, after] of [...wanted].sort(([a], [b]) => a.localeCompare(b))) {
    const before = await project.read(path);
    if (before === undefined) throw new ApplyError(`${path} is not a text file, or it is too large to change here.`);
    if (before !== null && !known(path)) throw new ApplyError(`${path} exists but is not one of the files you may change. Leave it as it is.`);
    if (before !== after) changes.push({ path, before, after });
  }
  if (changes.length === 0) throw new ApplyError("The answer changes nothing in the project.");
  return changes;
}

const BLOCK = /^<(file|edit) path=["']([^"'\n]+)["']\s*>[ \t]*\n([\s\S]*?)^<\/\1>[ \t]*$/gm;
const DELETE = /^<delete path=["']([^"'\n]+)["']\s*(?:\/>|>\s*<\/delete>)[ \t]*$/gm;
const PIECE = /^<{5,}[ ]*SEARCH[ \t]*\n([\s\S]*?)^={5,}[ \t]*\n([\s\S]*?)(?:^>{5,}[ ]*REPLACE[ \t]*$|(?![\s\S]))/gm; // the last mark is often forgotten

/** The files in an answer, as path and new text. null deletes. */
export function readChanges(answer: string, texts: ReadonlyMap<string, string>, shown: ReadonlySet<string>): Map<string, string | null> {
  const result = new Map<string, string | null>();
  const text = answer.replaceAll("\r\n", "\n");
  let blocks = 0;
  const outside = text.replace(BLOCK, (_all, kind: string, name: string, inner: string) => {
    blocks++;
    const path = safePath(name);
    const now = result.has(path) ? result.get(path)! : texts.get(path);
    if (now !== undefined && now !== null && !shown.has(path) && !result.has(path)) {
      throw new ApplyError(`${path} exists and you had not seen it. Here it is now.`, path);
    }
    // Small models put an edit in a file block. Its marks must never end up in a file.
    const marked = /^<{5,}[ ]*SEARCH[ \t]*$/m.test(inner);
    if (kind === "file" && !marked) result.set(path, unfence(inner));
    else if (typeof now !== "string") throw new ApplyError(`${path} does not exist, so it cannot be edited. Create it with a file block.`);
    else result.set(path, edit(path, now, inner));
    return "";
  });
  if (/^<(file|edit) path=/m.test(outside)) throw new ApplyError("A file block is not closed, so the answer may be cut off. Close each one with </file> or </edit>.");
  for (const m of outside.matchAll(DELETE)) {
    blocks++;
    const path = safePath(m[1]!);
    if (!texts.has(path)) throw new ApplyError(`${path} does not exist, so it cannot be deleted.`);
    result.set(path, null);
  }
  if (blocks === 0) throw new ApplyError("There is no file block in the answer.");
  return result;
}

/** Models like to put a code fence inside the block. A Markdown file may really start with one, so both ends must match. */
function unfence(inner: string): string {
  const m = /^\s*```[\w+.-]*\n([\s\S]*?\n)```\s*$/.exec(inner);
  const text = m && !/^```/m.test(m[1]!) ? m[1]! : inner;
  return text.trim() === "" ? "" : text.replace(/\n*$/, "\n");
}

function edit(path: string, now: string, inner: string): string {
  let text = now;
  let pieces = 0;
  const rest = inner.replace(PIECE, (_all, search: string, replacement: string) => {
    pieces++;
    text = replaceOnce(path, text, search, replacement);
    return "";
  });
  if (pieces === 0 || /^<{5,}[ ]*SEARCH/m.test(rest)) throw new ApplyError(`The edit of ${path} has no complete SEARCH and REPLACE part.`);
  return text;
}

/** Replaces whole lines. Spaces at the ends of lines may differ; anything else has to match exactly once. */
function replaceOnce(path: string, text: string, search: string, replacement: string): string {
  if (!search.trim()) throw new ApplyError(`An edit of ${path} has an empty SEARCH part.`);
  const clean = (lines: string[]) => lines.map((l) => l.trimEnd());
  const all = text.split("\n");
  const wanted = clean(search.replace(/\n$/, "").split("\n"));
  const have = clean(all);
  const found: number[] = [];
  for (let i = 0; i + wanted.length <= have.length; i++) if (wanted.every((l, k) => have[i + k] === l)) found.push(i);
  const what = `"${wanted.find((l) => l.trim())!.trim().slice(0, 80)}"`;
  if (found.length === 0) throw new ApplyError(`The SEARCH part that starts with ${what} is not in ${path}. Copy the lines exactly, or give the whole file.`);
  if (found.length > 1) throw new ApplyError(`The SEARCH part that starts with ${what} is ${found.length} times in ${path}. Include more lines around it.`);
  all.splice(found[0]!, wanted.length, ...(replacement === "" ? [] : replacement.replace(/\n$/, "").split("\n")));
  return all.join("\n");
}
