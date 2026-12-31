import type { GuideAnswer } from "../shared/guide.ts";
import { allMet, type Verdicts } from "../shared/progress.ts";
import { parseSpec, type Requirement } from "../shared/spec.ts";
import type { SpecFile, SpecSummary } from "../shared/types.ts";
import { api } from "./api.ts";

/** The questions that help to describe a new spec, and how far the person is. */
export interface Guide {
  idea: string;
  answers: GuideAnswer[];
  /** The question on the page. -1 is the idea, and the number of questions is the description. */
  at: number;
  /** The description these answers made, to tell whether the person edited it. */
  made?: string;
}

/** A spec as it is being worked on. It is kept in the browser until it is saved (R8). */
export interface Work {
  /** How the description of a new spec is made. Missing until the person chooses. */
  way?: "write" | "guide";
  guide?: Guide;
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

export const numberedIn = (body: string): Required<Requirement>[] => parseSpec(body).requirements.filter((r): r is Required<Requirement> => r.number !== undefined);

export const settle = (id: string, met: boolean): Promise<SpecFile> => api<SpecFile>("POST", `/api/specs/${id}/settle`, { met });

/** After something was saved: the spec is done again when the verdicts that still count say so. Otherwise the server has already set its status. */
export async function settleSaved(project: string, file: SpecFile): Promise<SpecFile> {
  return file.status === "implemented" && allMet(numberedIn(file.body), loadVerdicts(project, file.id)) ? settle(file.id, true) : file;
}

/** The specs, after bringing the files up to date whose status is behind. */
export async function loadSpecs(project: string): Promise<SpecSummary[]> {
  const { specs } = await api<{ specs: SpecSummary[] }>("GET", "/api/specs");
  return Promise.all(
    specs.map(async (s) => {
      if (!s.behind) return s;
      const met = allMet(s.numbered, loadVerdicts(project, s.id));
      return settle(s.id, met).then(({ status }) => ({ ...s, status }), () => s); // a file that cannot be written still shows how far it is
    }),
  );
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
  return Boolean(work.description.trim() || work.guide?.idea.trim() || work.change.trim() || Object.values(work.answers).some((a) => a.trim()) || work.body.trim() !== (work.file?.body.trim() ?? ""));
}

export function storeWork(project: string, id: string | null, work: Work | null): void {
  try {
    if (work && isUnsaved(work)) localStorage.setItem(key(project, id), JSON.stringify(work));
    else localStorage.removeItem(key(project, id));
  } catch {
    // storage is full or off: the work is still on the page
  }
}
