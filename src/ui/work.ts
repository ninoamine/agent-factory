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
