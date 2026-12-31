import type { SpecStatus } from "./spec.ts";
import type { Verdict } from "./types.ts";

/** Verdicts by the number of their requirement. */
export type Verdicts = Record<number, Verdict>;

export const STATES: Record<SpecStatus, string> = { draft: "Draft", approved: "Approved", implemented: "Implemented", done: "Done" };

/** The verdict that counts for a requirement: one given for this text, before its task changed again. */
function counts(verdict: Verdict | undefined, text: string): verdict is Verdict {
  return verdict !== undefined && verdict.requirement === text && !verdict.outdated;
}

/** How many requirements are met. */
export const metOf = (numbered: { number: number; text: string }[], verdicts: Verdicts): number =>
  numbered.filter((r) => counts(verdicts[r.number], r.text) && verdicts[r.number]!.result === "met").length;

export const allMet = (numbered: { number: number; text: string }[], verdicts: Verdicts): boolean => numbered.length > 0 && metOf(numbered, verdicts) === numbered.length;

/** The status a spec should have (R12 of verify). `met` says whether every requirement is, when that was just found out. */
export function statusFor(now: SpecStatus, tasks: { done: boolean }[], stale: boolean, met: boolean = now === "done"): SpecStatus {
  if (now === "draft") return "draft";
  if (tasks.length === 0 || stale || tasks.some((t) => !t.done)) return "approved";
  return met ? "done" : "implemented";
}
