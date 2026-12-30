import type { Verdicts } from "../shared/progress.ts";
import type { SpecFile } from "../shared/types.ts";

/** A spec as it is being worked on. It is kept in the browser until it is saved (R8). */
export interface Work {
  description: string;
  body: string;
  /** The body before the model's last change, to compare and to undo. */
  previous?: string;
  /** The saved file this work started from. */
  file?: SpecFile;
  answers: Record<string, string>;
  change: string;
}

export const emptyWork: Work = { description: "", body: "", answers: {}, change: "" };

/** Unfinished work of any other page, under a name of its own. */
export function loadDraft<T>(project: string, name: string): T | null {
  try {
    const text = localStorage.getItem(`agent-factory ${project} ${name}`);
    return text ? (JSON.parse(text) as T) : null;
  } catch {
    return null;
  }
}

export function storeDraft(project: string, name: string, value: unknown): void {
  try {
    if (value === null) localStorage.removeItem(`agent-factory ${project} ${name}`);
    else localStorage.setItem(`agent-factory ${project} ${name}`, JSON.stringify(value));
  } catch {
    // storage is full or off: the work is still on the page
  }
}

export const loadVerdicts = (project: string, id: string): Verdicts => loadDraft<Verdicts>(project, `${id}/verify`) ?? {};
export const storeVerdicts = (project: string, id: string, verdicts: Verdicts): void => storeDraft(project, `${id}/verify`, verdicts);

/** The code of a task changed, so what was said about its requirements no longer counts. */
export function outdate(project: string, id: string, requirements: number[]): void {
  const verdicts = loadVerdicts(project, id);
  for (const n of requirements) if (verdicts[n]) verdicts[n] = { ...verdicts[n], outdated: true };
  storeVerdicts(project, id, verdicts);
}

const key = (project: string, id: string | null): string => `agent-factory ${project} ${id ?? "/new"}`;

export function loadWork(project: string, id: string | null): Work | null {
  try {
    const text = localStorage.getItem(key(project, id));
    return text ? { ...emptyWork, ...(JSON.parse(text) as Partial<Work>) } : null;
  } catch {
    return null;
  }
}

export function isUnsaved(work: Work): boolean {
  return Boolean(work.description.trim() || work.change.trim() || Object.values(work.answers).some((a) => a.trim()) || work.body.trim() !== (work.file?.body.trim() ?? ""));
}

export function storeWork(project: string, id: string | null, work: Work | null): void {
  try {
    if (work && isUnsaved(work)) localStorage.setItem(key(project, id), JSON.stringify(work));
    else localStorage.removeItem(key(project, id));
  } catch {
    // storage is full or off: the work is still on the page
  }
}
