import type { SpecStatus } from "./spec.ts";
import type { SpecSummary, Verdict } from "./types.ts";

/** Verdicts by the number of their requirement. */
export type Verdicts = Record<number, Verdict>;

export const STATES = { draft: "Draft", approved: "Approved", implemented: "Implemented", done: "Done" } as const;
export type State = keyof typeof STATES;

/** The verdict that counts for a requirement: one given for this text, before its task changed again. */
function counts(verdict: Verdict | undefined, text: string): verdict is Verdict {
  return verdict !== undefined && verdict.requirement === text && !verdict.outdated;
}

/** How far a spec is: implemented once all its tasks are done, done once every requirement is met too (R12 of verify). */
export function progress(spec: { status: SpecStatus } & Pick<SpecSummary, "numbered" | "tasks" | "done" | "stale">, verdicts: Verdicts): { state: State; met: number } {
  const met = spec.numbered.filter((r) => counts(verdicts[r.number], r.text) && verdicts[r.number]!.result === "met").length;
  const built = spec.status === "approved" && spec.tasks > 0 && spec.done === spec.tasks && !spec.stale;
  return { met, state: !built ? spec.status : spec.numbered.length > 0 && met === spec.numbered.length ? "done" : "implemented" };
}
