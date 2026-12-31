/** The spec format: a small header, then Markdown with known section titles. Used on both sides. */

/** How far a spec is, as its file says. The last two are approved too (R12 of verify). */
export type SpecStatus = "draft" | "approved" | "implemented" | "done";

export interface Requirement {
  /** Missing when the line has no R number. */
  number?: number;
  text: string;
}

export interface Section {
  title: string;
  text: string;
}

export interface Spec {
  title: string;
  sections: Section[];
  goal: string;
  requirements: Requirement[];
  questions: string[];
}

const GOAL = "goal";
const REQUIREMENTS = "requirements";
const QUESTIONS = "open questions";

/** A list item with an optional R number, however a model decorates it: "- R1", "1. **R1:**", "R1 -". */
const ITEM = /^(?:[-*+]|\d+[.)])\s+(.*)$/;
const NUMBERED = /^\**R[- ]?(\d+)([a-z]?)\b\**\s*(?:[:.)–—-]+\**)?\s*\**\s*(.*)$/;

/** The items of a list. Indented and unmarked lines belong to the item above them. */
function items(text: string): string[] {
  const found: string[] = [];
  for (const line of text.split("\n")) {
    const item = ITEM.exec(line)?.[1] ?? (/^\**R\d+\b/.test(line) ? line : undefined);
    if (item !== undefined) found.push(item.trim());
    else if (line.trim() && !/^#{3,}\s/.test(line) && found.length > 0) found[found.length - 1] += `\n${line.trimEnd()}`;
  }
  return found;
}

function requirement(item: string): Requirement {
  const [first = "", ...rest] = item.split("\n");
  const m = NUMBERED.exec(first);
  if (!m) return { text: item };
  const text = [m[3], ...rest].join("\n");
  return m[2] ? { text } : { number: Number(m[1]), text }; // "R3a" is not a number of its own
}

export function parseSpec(body: string): Spec {
  let title = "";
  const sections: Section[] = [];
  let fence = false;
  for (const line of body.replaceAll("\r\n", "\n").split("\n")) {
    if (/^\s*```/.test(line)) fence = !fence;
    const heading = fence ? null : /^(#{1,2})\s+(.+?)\s*#*$/.exec(line);
    if (heading?.[1] === "#" && !title && sections.length === 0) title = heading[2]!;
    else if (heading) sections.push({ title: heading[2]!, text: "" });
    else if (sections.length > 0) sections.at(-1)!.text += `${line}\n`;
  }
  for (const s of sections) s.text = s.text.replace(/^\n+/, "").trimEnd();
  const text = (name: string) => sections.find((s) => sectionIs(s, name))?.text ?? "";
  return {
    title,
    sections,
    goal: text(GOAL).trim(),
    requirements: items(text(REQUIREMENTS)).map(requirement),
    // Models like to write "- None" instead of leaving the section out.
    questions: items(text(QUESTIONS)).filter((q) => !/^\W*(none|aucune?|n\/a)\b.{0,40}$/i.test(q)),
  };
}

const sectionIs = (s: Section, name: string): boolean => s.title.toLowerCase().replace(/[*:]/g, "").trim() === name;
export const isGoal = (s: Section): boolean => sectionIs(s, GOAL);
export const isRequirements = (s: Section): boolean => sectionIs(s, REQUIREMENTS);
export const isQuestions = (s: Section): boolean => sectionIs(s, QUESTIONS);

/** What keeps a spec from being approved (R9). */
export function problems(spec: Spec): string[] {
  const found: string[] = [];
  if (!spec.title) found.push("It has no title.");
  if (!spec.goal) found.push("It has no goal.");
  if (spec.requirements.length === 0) found.push("It has no requirement.");
  const seen = new Set<number>();
  for (const { number, text } of spec.requirements) {
    if (number === undefined) found.push(`A requirement has no number: “${text.split("\n")[0]!.slice(0, 60)}”.`);
    else if (seen.has(number)) found.push(`R${number} is used twice.`);
    else seen.add(number);
    if (number !== undefined && !text.trim()) found.push(`R${number} is empty.`);
  }
  const n = spec.questions.length;
  if (n > 0) found.push(n === 1 ? "One question is still open." : `${n} questions are still open.`);
  return found;
}

export interface Changes {
  added: Set<number>;
  changed: Set<number>;
  removed: Requirement[];
  /** Names of the other parts that differ: the title, the goal and so on. Questions are left out: they come and go. */
  others: string[];
}

/** What a new version did to the requirements (R6). */
export function compare(before: Spec, after: Spec): Changes {
  const old = new Map(before.requirements.map((r) => [r.number, r]));
  const now = new Set(after.requirements.map((r) => r.number));
  const added = new Set<number>();
  const changed = new Set<number>();
  for (const { number, text } of after.requirements) {
    if (number === undefined) continue;
    const was = old.get(number);
    if (!was) added.add(number);
    else if (was.text !== text) changed.add(number);
  }
  const texts = (spec: Spec) => new Map([["Title", spec.title], ...spec.sections.filter((s) => !isRequirements(s) && !isQuestions(s)).map((s): [string, string] => [s.title, s.text.trim()])]);
  const [was, is] = [texts(before), texts(after)];
  const others = [...new Set([...was.keys(), ...is.keys()])].filter((name) => was.get(name) !== is.get(name));
  return { added, changed, removed: before.requirements.filter((r) => !now.has(r.number)), others };
}

/** The Markdown document in an answer, without the talk, the code fence or the header around it. */
export function unwrap(answer: string): string {
  let text = answer.replaceAll("\r\n", "\n").trim();
  const fenced = /^[^#]*?```(?:markdown|md)?\n([\s\S]*?)\n?```\s*[^#]*$/i.exec(text);
  if (fenced) text = fenced[1]!;
  return text.replace(/^---\n[\s\S]*?\n---\n/, "");
}

/**
 * Turns a model's answer into the body of a spec, or null when it is not one (R12).
 * It removes what models add around the text and numbers what they left unnumbered.
 */
export function readAnswer(answer: string, before?: Spec): string | null {
  const text = unwrap(answer);
  const start = text.search(/^# /m);
  if (start < 0) return null;
  const spec = parseSpec(text.slice(start));
  if (!spec.title || spec.requirements.length === 0) return null;
  const used = new Set<number>();
  let last = Math.max(0, ...[...spec.requirements, ...(before?.requirements ?? [])].map((r) => r.number ?? 0));
  const numbered = spec.requirements.map((r) => {
    const number = r.number === undefined || used.has(r.number) ? ++last : r.number;
    used.add(number);
    return `- R${number} ${r.text}`;
  });
  const sections = spec.sections
    .filter((s) => !isQuestions(s) || spec.questions.length > 0)
    .map((s) => {
      const list = isRequirements(s) ? numbered : isQuestions(s) ? spec.questions.map((q) => `- ${q}`) : null;
      return `## ${s.title.replace(/[*:]+/g, "").trim()}\n\n${list ? list.join("\n") : s.text}`;
    });
  return [`# ${spec.title.replace(/^(spec(ification)?|title)\s*:\s*/i, "")}`, ...sections].join("\n\n") + "\n";
}

/** A folder name from a title: "Écran d'accueil" gives "ecran-d-accueil". */
export function slug(title: string): string {
  const s = title.normalize("NFD").replace(/\p{M}/gu, "").toLowerCase().replace(/[^a-z0-9]+/g, "-").slice(0, 50).replace(/^-+|-+$/g, "");
  return s || "spec";
}
