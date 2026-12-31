import { createHash } from "node:crypto";
import type { Requirement } from "../shared/spec.ts";
import type { Quote, Verdict } from "../shared/types.ts";
import { choose } from "./build.ts";
import { ModelError } from "./errors.ts";
import { pickForRequirement, verifyPrompt } from "./prompts.ts";

/** Changes when any file does that the model may see (R8). */
export function fingerprintOf(texts: ReadonlyMap<string, string>): string {
  const hash = createHash("sha256");
  for (const [path, text] of [...texts].sort(([a], [b]) => (a < b ? -1 : 1))) hash.update(`${path}\0${text.length}\0${text}`);
  return hash.digest("hex").slice(0, 16);
}

export interface VerifyHandlers {
  /** Returns the answer, cut off after `limit` characters. */
  ask(prompt: string, limit?: number): Promise<string>;
  onRead(files: string[]): void;
  /** Fail when the answer cannot be read, for a backup to try. */
  strict?: boolean;
}

/** Far more than a verdict takes. Small models can go on correcting themselves without end. */
const MAX_ANSWER = 6_000;

/** Judges one requirement (R2). */
export async function verify(texts: ReadonlyMap<string, string>, spec: string, requirement: Requirement, budget: number, h: VerifyHandlers): Promise<Verdict> {
  const line = `R${requirement.number} ${requirement.text}`;
  const shown = await choose(texts, [], budget, (names) => h.ask(pickForRequirement(spec, line, names, budget)));
  const paths = [...shown].sort();
  h.onRead(paths);
  const files = paths.map((path) => ({ path, text: texts.get(path)! }));
  const names = [...texts.keys()].filter((p) => !shown.has(p)).sort();
  const prompt = verifyPrompt(spec, line, files, names);
  let answer = await h.ask(prompt, MAX_ANSWER);
  if (verdictsIn(answer).size === 0 || contradicts(answer, texts)) answer = await h.ask(prompt, MAX_ANSWER); // small models lose the format now and then
  if (h.strict && verdictsIn(answer).size === 0) throw new ModelError("Its answer could not be read.");
  return { number: requirement.number!, requirement: requirement.text, code: fingerprintOf(texts), ...readVerdict(answer, texts) };
}

const VERDICT = /^[\s>#*_-]*verdict[\s*_]*:?[\s*_:"'`]*(not[\s_-]+met|unmet|partly|partially|met|cannot|can't|unclear|unknown)/gim;
const FIELD = /^[\s>#*_-]*(verdict|why|reason|quotes?|evidence)[\s*_]*:/i;
const PART = /^\s*(?:[-*+]|\d+[.)])?\s*[*_`]*(yes|no)[*_`]*\s*[:–—-]+[*_]*\s*(.+)$/i;

/** Every verdict in an answer. A model that corrects itself gives more than one. */
function verdictsIn(answer: string): Set<Verdict["result"]> {
  return new Set([...answer.matchAll(VERDICT)].map((m) => (/^met$/i.test(m[1]!) ? "met" : /^(not|unmet|part)/i.test(m[1]!) ? "not met" : "unclear")));
}

/**
 * What models write after "no:" when nothing is missing, such as "none found." or "no part of R5 is missing".
 * It has to be the whole line: "nothing refuses it" and "no part of R5 is there" are real gaps.
 */
const LACKING = "(?:missing|absent|lacking|left out|unmet|not met|violated)";
const OF_IT = "(?: (?:of|in|from|for) (?:r\\d+|it|(?:the|this) requirement))?";
const NOTHING = new RegExp(
  `^(?:${[
    "no|n/a|not applicable|aucune?|rien",
    `(?:none|nothing)(?: (?:else|more|at all))?(?: (?:(?:was |were )?(?:found|identified|noted|detected)|applicable|to report|(?:is |are |was |were )?${LACKING}${OF_IT}))?`,
    `no (?:other )?(?:parts?|things?|items?|elements?|conditions?|aspects?|requirements?)${OF_IT} (?:is |are |was |were )?${LACKING}`,
    `no (?:other )?(?:(?:missing|unmet) (?:parts?|things?|items?|elements?|conditions?|aspects?|requirements?)|gaps?|differences?|discrepanc(?:y|ies)|deviations?)${OF_IT}(?: (?:was |were )?(?:found|identified|noted|detected))?`,
  ].join("|")})$`,
  "i",
);
const nothing = (part: string): boolean => NOTHING.test(part.replace(/[*_`"']/g, "").replace(/^[\s([-]+|[\s.!;,)\]]+$/g, "").replace(/\s+/g, " "));

/** "Not met", though the model wrote itself that nothing is missing. There would be nothing to correct. */
const contradicts = (answer: string, texts: ReadonlyMap<string, string>): boolean => readVerdict(answer, texts).why === UNFOUNDED;
const UNFOUNDED = "The model says it is not met, but also that nothing is missing. Read the code yourself, or verify this requirement again.";

/** Reads an answer, and trusts only the quotes that are in the files (R3, R4). */
export function readVerdict(answer: string, texts: ReadonlyMap<string, string>): Pick<Verdict, "result" | "why" | "missing" | "quotes"> {
  const [result, ...others] = verdictsIn(answer);
  if (!result) return { result: "unclear", why: "The model's answer could not be read. Verify this requirement again.", missing: [], quotes: [] };
  const lines = answer.replaceAll("\r\n", "\n").split("\n");
  const missing: string[] = [];
  const why: string[] = [];
  const quotes: Quote[] = [];
  let field = "";
  let complete = false;
  for (const line of lines) {
    const found = FIELD.exec(line);
    if (found) field = found[1]!.toLowerCase();
    if (field === "") {
      const part = PART.exec(line);
      if (part?.[1]!.toLowerCase() !== "no") continue;
      if (nothing(part[2]!)) complete = true;
      else missing.push(part[2]!.trim());
    } else if (/^(why|reason)$/.test(field)) {
      why.push((found ? line.slice(found[0].length) : line).replace(/^[\s*_]+/, "").trim());
    } else if (/^(quote|evidence)/.test(field)) {
      const quote = findQuote(found ? line.slice(found[0].length) : line, texts);
      if (quote && !quotes.some((q) => q.path === quote.path && q.line === quote.line)) quotes.push(quote);
    }
  }
  const text = why.join(" ").trim();
  if (others.length > 0) return { result: "unclear", why: "The model gave two different verdicts in one answer. Read the code yourself, or verify this requirement again.", missing, quotes };
  if (result === "met") {
    if (missing.length > 0) return { result: "not met", why: text, missing, quotes };
    if (quotes.length === 0) return { result: "unclear", why: `The model says it is met, but quotes no line that is in the files. ${text}`.trim(), missing, quotes };
    return { result: "met", why: text, missing, quotes };
  }
  if (result === "not met" && complete && missing.length === 0) return { result: "unclear", why: UNFOUNDED, missing, quotes };
  return { result, why: text, missing, quotes };
}

const TEST = /(^|\/)(tests?|__tests__|specs?|e2e)\/|(^|\/)test_[^/]*$|[._-](test|spec|tests)\.[^/.]+$|Tests?\.[a-z]+$/;
const plain = (s: string): string => s.replace(/\s+/g, " ").trim();

/** "- app/main.py: `line`" when that line is in that file. */
function findQuote(line: string, texts: ReadonlyMap<string, string>): Quote | null {
  const m = /^[\s\-*+>\d.)]*[`"'*_<]*([^\s`"'*:<>]+)[`"'*_>]*(?::\d+(?:-\d+)?)?[`"'*_>]*\s*(?::|–|—|-)\s*(.+)$/.exec(line);
  if (!m) return null;
  const path = m[1]!.replace(/^\.\//, "");
  const text = texts.get(path);
  if (text === undefined) return null;
  const raw = m[2]!.trim();
  const inside = /^(`+)\s*(.+?)\s*\1/.exec(raw)?.[2];
  const wanted = [inside, raw].filter((s) => s !== undefined).map(plain).filter((s) => s.replace(/[^\p{L}\p{N}]/gu, "").length >= 3);
  const lines = text.split("\n");
  for (const w of wanted) {
    let at = lines.findIndex((l) => plain(l).includes(w));
    if (at < 0) at = joined(lines, w);
    if (at >= 0) return { path, line: at + 1, text: (plain(lines[at]!).includes(w) ? lines[at]!.trim() : w).slice(0, 300), test: TEST.test(path) };
  }
  return null;
}

/** Where a quote starts that puts a few lines on one, or -1. */
function joined(lines: string[], wanted: string): number {
  return lines.findIndex((first, i) => {
    if (!first.trim() || !wanted.startsWith(plain(first))) return false;
    let text = plain(first);
    for (let k = i + 1; k < lines.length && text.length < wanted.length; k++) text = plain(`${text} ${lines[k]}`);
    return text.startsWith(wanted);
  });
}
