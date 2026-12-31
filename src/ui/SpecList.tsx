import { useEffect, useState } from "react";
import { progress, STATES } from "../shared/progress.ts";
import type { SpecSummary } from "../shared/types.ts";
import { api } from "./api.ts";
import { loadVerdicts, loadWork } from "./work.ts";

const count = (n: number, one: string): string => `${n} ${one}${n === 1 ? "" : "s"}`;

export function SpecList({ project }: { project: string }) {
  const [specs, setSpecs] = useState<SpecSummary[] | null>(null);
  const [error, setError] = useState("");
  useEffect(() => {
    api<{ specs: SpecSummary[] }>("GET", "/api/specs").then((r) => setSpecs(r.specs), (e: Error) => setError(e.message));
  }, []);
  const started = loadWork(project, null) !== null;

  return (
    <>
      <div className="title">
        <h1>Specs</h1>
        <a className="button primary" href="#/new">{started ? "Continue the new spec" : "New spec"}</a>
      </div>
      <p className="muted"><code>{project}</code></p>
      {error && <p className="notice bad" role="alert">{error}</p>}
      {specs?.length === 0 && (
        <p className="empty">This project has no spec yet. Start with one feature: describe it in your own words, and the model turns it into requirements you can check.</p>
      )}
      {specs && specs.length > 0 && (
        <ul className="specs">
          {specs.map((s) => ({ s, ...progress(s, loadVerdicts(project, s.id)) })).map(({ s, state, met }) => (
            <li key={s.id}>
              <a href={`#/spec/${s.id}`}>{s.title}</a>
              <span className={`tag ${state}`}>{STATES[state]}</span>
              {state === "implemented" && <a className="next" href={`#/spec/${s.id}/verify`} aria-label={`Verify ${s.title}`}>Verify</a>}
              <span className="muted">
                {s.problem ?? [count(s.requirements, "requirement"), s.questions > 0 && count(s.questions, "open question"), s.tasks > 0 && `${s.done} of ${count(s.tasks, "task")} done`, s.stale && "changed after its tasks were saved", state === "implemented" && `${met} of ${s.numbered.length} met`, loadWork(project, s.id) && "changes not saved"].filter(Boolean).join(", ")}
              </span>
            </li>
          ))}
        </ul>
      )}
    </>
  );
}
