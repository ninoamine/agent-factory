import { useEffect, useState } from "react";
import { allMet, metOf, STATES, type Verdicts } from "../shared/progress.ts";
import { parseSpec, type Requirement } from "../shared/spec.ts";
import { parseTasks, type Task } from "../shared/tasks.ts";
import type { Verdict, VerifyState } from "../shared/types.ts";
import { api, ask } from "./api.ts";
import { Inline } from "./Inline.tsx";
import { useReturn } from "./pages.tsx";
import { Elapsed, TookOver, useAnswer, Writing } from "./useAnswer.tsx";
import { loadVerdicts, numberedIn, settle, storeDraft, storeVerdicts } from "./work.ts";

const WORDS: Record<Verdict["result"], string> = { met: "Met", "not met": "Not met", unclear: "Cannot tell" };

/** What the model is asked to correct (R9 of verify). */
const reason = (v: Verdict): string => [`R${v.number} is not met. ${v.why}`.trim(), ...v.missing.map((m) => `- Missing: ${m}`)].join("\n");

export function VerifyPage({ id, project }: { id: string; project: string }) {
  const [state, setState] = useState<VerifyState | null>(null);
  const [verdicts, setVerdicts] = useState<Verdicts>(() => loadVerdicts(project, id));
  /** The status was written while this page was open, so there is something to commit. */
  const [wrote, setWrote] = useState(false);
  const [current, setCurrent] = useState<number | null>(null);
  const [left, setLeft] = useState(0);
  const [error, setError] = useState("");
  const { answer, running, start, stop } = useAnswer();

  /** Writes the status of the spec when the verdicts say that it is another one. */
  async function follow(now: Pick<VerifyState, "spec" | "stale">, met: boolean) {
    if (now.spec.status === "draft") return;
    try {
      const { status } = await settle(id, met);
      setState((s) => s && { ...s, spec: { ...s.spec, status } });
      if (status !== now.spec.status) setWrote(true);
    } catch (e) {
      setError(`The status in specs/${id}/spec.md could not be written: ${(e as Error).message}`);
    }
  }

  const load = async () => {
    const now = await api<VerifyState>("GET", `/api/specs/${id}/verify`);
    setState(now);
    const numbered = numberedIn(now.spec.body);
    const verdicts = loadVerdicts(project, id); // correcting a task on another page changes them
    setVerdicts(verdicts);
    // Verdicts for the code as it is now are proof enough. Older ones count only for a file that never got a status.
    const met = allMet(numbered, verdicts);
    if (now.spec.status === "approved" || (now.spec.status === "implemented" && met && numbered.every((r) => verdicts[r.number]!.code === now.code))) await follow(now, met);
  };
  const open = () => void load().catch((e: Error) => setError(e.message));
  useEffect(open, []);
  useReturn(open);

  if (!state) return error ? <p className="notice bad" role="alert">{error}</p> : null;

  const spec = parseSpec(state.spec.body);
  const tasks = parseTasks(state.body ?? "");
  const approved = state.spec.status !== "draft";
  const requirements = numberedIn(state.spec.body);
  const waiting = (n: number): Task | undefined => tasks.find((t) => !t.done && t.covers.includes(n));
  const verdictOf = (r: Required<Requirement>): Verdict | undefined => (verdicts[r.number]?.requirement === r.text ? verdicts[r.number] : undefined);
  const built = requirements.filter((r) => !waiting(r.number)).map((r) => r.number);
  const given = requirements.flatMap((r) => verdictOf(r) ?? []);
  const old = given.some((v) => v.outdated || v.code !== state.code);
  const reached = state.spec.status;
  const met = metOf(requirements, verdicts);

  function verify(numbers: number[]) {
    setError("");
    setLeft(numbers.length);
    void start((signal, onEvent) => ask(`/api/specs/${id}/verify`, { numbers }, signal, onEvent), {
      verifying: setCurrent,
      verdict: (v) => {
        setLeft((n) => n - 1);
        void judged(v);
      },
    });
  }

  /** A task can be corrected on another page while the model reads. Then this verdict is about code that is gone. */
  async function judged(v: Verdict) {
    const now = await api<VerifyState>("GET", `/api/specs/${id}/verify`).then((s) => s.code, () => v.code);
    setState((s) => s && { ...s, code: now });
    keep(now === v.code ? v : { ...v, outdated: true });
  }

  const keep = (v: Verdict) => {
    const next = { ...loadVerdicts(project, id), [v.number]: v };
    storeVerdicts(project, id, next);
    setVerdicts(next);
    if (v.result !== "met" || allMet(requirements, next)) void follow(state!, v.result === "met");
  };

  /** The person decides, when the model cannot tell or is wrong (R13). */
  const markMet = (r: Required<Requirement>, v: Verdict) =>
    keep({ number: r.number, requirement: r.text, code: state!.code, result: "met", why: "You marked it as met.", missing: [], quotes: v.quotes, byPerson: true });

  /** Fills in what to ask for, on the page where it is asked. */
  function correct(v: Verdict) {
    const task = tasks.findLast((t) => t.done && t.covers.includes(v.number));
    if (task) storeDraft(project, `${id}/tasks/${task.number}/note`, reason(v));
    else storeDraft(project, `${id}/tasks/change`, `Add a task for R${v.number}. ${reason(v)}`);
    location.hash = task ? `/spec/${id}/tasks/${task.number}` : `/spec/${id}/tasks`;
  }

  return (
    <>
      <p className="back"><a href={`#/spec/${id}`}>{spec.title}</a></p>
      <div className="title">
        <h1>Verify</h1>
        {given.length > 0 && <span className="tag">{met} of {requirements.length} met</span>}
      </div>
      <p className="lead">The model reads the code of the project, not of one task, against each requirement of this spec, and quotes the lines that prove its answer. It does not run the code, so run your checks first. It can be wrong: read the quotes.</p>
      {!approved && <p className="notice bad" role="alert">The spec is a draft again. Approve it to verify the code.</p>}
      {error && <p className="notice bad" role="alert">{error}</p>}
      {reached === "done" && !running && <p className="notice reached" role="status">This spec is <strong>{STATES.done}</strong>: its tasks are built and every requirement is met.{wrote && <> Its file says so too, so there is a change to <a href="#/changes">commit</a>.</>}</p>}
      {reached === "implemented" && given.length === requirements.length && !running && <p className="notice older" role="status">This spec is <strong>{STATES.implemented}</strong>. It is {STATES.done} once every requirement is met.</p>}
      {old && !running && <p className="notice older" role="status">The code changed after some of these verdicts. They are marked as older.</p>}

      <div className="actions">
        {running ? (
          <button key="stop" onClick={stop}>Stop</button>
        ) : (
          <button key="go" className={given.length === 0 || old ? "primary" : undefined} disabled={!approved || built.length === 0} onClick={() => verify(built)}>
            {built.length === requirements.length ? "Verify the spec" : `Verify the ${built.length} built`}
          </button>
        )}
        {running && <Elapsed key={current} word={current === null ? "Reading the code" : `Checking R${current}, ${left} left`} />}
      </div>
      {built.length < requirements.length && <p className="muted note">Requirements that still wait for a task are left out.</p>}
      {answer && (running || answer.phase === "done") && <TookOver answer={answer} />}
      {answer && !running && answer.phase !== "done" && <Writing answer={{ ...answer, text: "", thinking: "" }} running={false} />}

      <ol className="verdicts">
        {requirements.map((r) => {
          const v = verdictOf(r);
          const task = waiting(r.number);
          const now = running && current === r.number;
          const tested = v?.quotes.some((q) => q.test);
          return (
            <li key={r.number} aria-busy={now}>
              <span className="number">R{r.number}</span>{" "}
              <div>
                <p className="text"><Inline text={r.text} /></p>
                {v && !now && (
                  <>
                    {v.why && <p className="text why"><Inline text={v.why} /></p>}
                    {v.missing.length > 0 && <ul className="missing">{v.missing.map((m, i) => <li key={i}><Inline text={m} /></li>)}</ul>}
                    {v.quotes.length > 0 && (
                      <details className="covers">
                        <summary>{v.quotes.length === 1 ? "1 line" : `${v.quotes.length} lines`} quoted{v.result === "met" && !v.byPerson && !tested && ", none from a test"}</summary>
                        <ul className="quotes">{v.quotes.map((q) => <li key={`${q.path}:${q.line}`}><span className="muted">{q.path}:{q.line}</span><code>{q.text}</code></li>)}</ul>
                      </details>
                    )}
                  </>
                )}
                {v?.outdated && !now && <p className="muted">Its task changed the code since, so this no longer counts. Verify it again.</p>}
                {!v && task && <p className="muted">Waits for <a href={`#/spec/${id}/tasks/${task.number}`}>T{task.number}</a></p>}
                <div className="actions">
                  {v?.result === "not met" && !now && <button disabled={running} onClick={() => correct(v)}>Correct it</button>}
                  {v && v.result !== "met" && !now && <button disabled={running} aria-label={`Mark R${r.number} as met`} onClick={() => markMet(r, v)}>Mark as met</button>}
                  <button className="quiet" disabled={running || !approved} onClick={() => verify([r.number])} aria-label={`Verify R${r.number}${v ? " again" : ""}`}>{v ? "Verify again" : "Verify"}</button>
                </div>
              </div>
              <span className="result">
                {now ? <span className="tag">Checking</span> : v && <span className={`tag ${v.result === "met" ? "done" : v.result === "not met" ? "unmet" : ""}`}>{WORDS[v.result]}</span>}
                {v && !now && (v.outdated || v.code !== state.code) && <span className="muted">Older</span>}
              </span>
            </li>
          );
        })}
      </ol>
    </>
  );
}
