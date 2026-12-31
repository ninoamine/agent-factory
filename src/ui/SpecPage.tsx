import { useEffect, useState, type FormEvent } from "react";
import { compare, isGoal, isQuestions, isRequirements, parseSpec, problems, type Changes, type Spec, type SpecStatus } from "../shared/spec.ts";
import { STATES } from "../shared/progress.ts";
import type { DraftRequest, SpecFile, SpecSummary } from "../shared/types.ts";
import { api, ask } from "./api.ts";
import { Inline } from "./Inline.tsx";
import { useReturn } from "./pages.tsx";
import { Progress, TookOver, useAnswer, Writing, type Answer } from "./useAnswer.tsx";
import { emptyWork, loadSpecs, loadWork, settleSaved, storeWork, type Work } from "./work.ts";

/** The work with nothing left to undo. */
const without = ({ previous: _, ...work }: Work): Work => work;

interface Props {
  /** null for a spec that has never been saved. */
  id: string | null;
  project: string;
}

export function SpecPage({ id, project }: Props) {
  const [work, setWork] = useState<Work | null>(() => loadWork(project, id) ?? (id === null ? emptyWork : null));
  const [error, setError] = useState("");
  const [saving, setSaving] = useState(false);
  const [editing, setEditing] = useState(false);
  const [summary, setSummary] = useState<SpecSummary | null>(null);
  const { answer, running, start, stop } = useAnswer();

  const open = (file: SpecFile) => setWork({ ...emptyWork, body: file.body, file });
  const load = () => {
    setError("");
    api<SpecFile>("GET", `/api/specs/${id}`).then(open, (e: Error) => setError(e.message));
  };
  useEffect(() => {
    if (id !== null && !work) load();
  }, []);
  useEffect(() => {
    if (work) storeWork(project, id, work);
  }, [work, project, id]);

  // How far its tasks are. Without it, the page still says whether the spec is approved.
  const saved = work?.file?.version;
  const sum = () => {
    if (saved) loadSpecs(project).then((specs) => setSummary(specs.find((s) => s.id === id) ?? null), () => {});
  };
  useEffect(sum, [saved, id, project]);
  useReturn(sum);

  if (!work) return error ? <p className="notice bad" role="alert">{error}</p> : null;
  const set = (change: Partial<Work>) => setWork((w) => w && { ...w, ...change });

  function draft(request: DraftRequest, done: (body: string) => void) {
    setError("");
    setEditing(false);
    void start((signal, onEvent) => ask("/api/specs/draft", { ...request, ...(id !== null && { id }) }, signal, onEvent), { document: done });
  }

  if (!work.body) {
    return (
      <Describe
        description={work.description}
        onChange={(description) => set({ description })}
        answer={answer}
        running={running}
        onStop={stop}
        onSend={() => draft({ description: work.description }, (body) => set({ body }))}
      />
    );
  }

  const spec = parseSpec(work.body);
  const blocking = problems(spec);
  const unsaved = work.body.trim() !== (work.file?.body.trim() ?? "");
  const changes = work.previous === undefined ? null : compare(parseSpec(work.previous), spec);
  const answers = spec.questions.map((question) => ({ question, answer: work.answers[question]?.trim() ?? "" })).filter((a) => a.answer);

  async function save(status: SpecStatus) {
    setSaving(true);
    setError("");
    try {
      const file = await settleSaved(project, await (id === null
        ? api<SpecFile>("POST", "/api/specs", { body: work!.body, status })
        : api<SpecFile>("PUT", `/api/specs/${id}`, { body: work!.body, status, version: work!.file?.version })));
      if (id === null) {
        const kept = { ...emptyWork, body: file.body, file, answers: work!.answers, change: work!.change };
        storeWork(project, null, null);
        storeWork(project, file.id, kept);
        location.replace(`#/spec/${file.id}`);
      } else {
        setEditing(false);
        setWork((w) => w && { ...without(w), body: file.body, file });
      }
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setSaving(false);
    }
  }

  function discard() {
    storeWork(project, id, null);
    if (id === null) {
      setWork({ ...emptyWork, description: work!.description });
      setEditing(false);
    } else load();
  }

  function update(e: FormEvent) {
    e.preventDefault();
    const before = work!.body;
    draft({ body: before, answers, change: work!.change }, (body) => {
      // An answer whose question came back was not taken in, so it stays to be sent again.
      const kept = parseSpec(body).questions.map((q) => [q, work!.answers[q] ?? ""]);
      set({ body, previous: before, answers: Object.fromEntries(kept), change: "" });
    });
  }

  const approved = work.file !== undefined && work.file.status !== "draft" && !unsaved;
  const state: SpecStatus = !approved ? "draft" : summary && summary.status !== "draft" ? summary.status : "approved";
  const started = (summary?.done ?? 0) > 0;
  const busy = running || saving;

  return (
    <>
      <div className="title">
        <h1>{spec.title || "Spec without a title"}</h1>
        <span className={`tag ${state}`}>{unsaved ? "Not saved" : STATES[state]}</span>
      </div>
      <p className="muted note">
        {work.file ? <code>specs/{work.file.id}/spec.md</code> : "Not in your project yet. Save it to create its file under specs."}
      </p>

      <div className="actions">
        {approved && <a className={state === "approved" ? "button primary" : "button plain"} href={`#/spec/${id}/tasks`}>Tasks</a>}
        {approved && started && <a className={state === "implemented" ? "button primary" : "button plain"} href={`#/spec/${id}/verify`}>Verify</a>}
        {!approved && <button className="primary" disabled={busy || blocking.length > 0} onClick={() => void save("approved")}>Approve</button>}
        {(unsaved || !work.file) && <button disabled={busy} onClick={() => void save("draft")}>Save draft</button>}
        <button disabled={busy} onClick={() => setEditing(!editing)}>{editing ? "Done editing" : "Edit text"}</button>
        {unsaved && <button className="quiet" disabled={busy} onClick={discard}>{work.file ? "Discard changes" : "Start over"}</button>}
      </div>
      {!approved && blocking.length > 0 && (
        <ul className="blocking" aria-label="Before you can approve">
          {blocking.map((p) => <li key={p}>{p}</li>)}
        </ul>
      )}
      {state === "implemented" && <p className="muted note">All tasks are done. Verify reads the code of the project against every requirement of this spec.</p>}
      {answer?.phase === "done" && <TookOver answer={answer} />}
      {error && <p className="notice bad" role="alert">{error}</p>}

      {changes && !editing && <ChangeSummary changes={changes} busy={busy} onUndo={() => setWork((w) => w && { ...without(w), body: w.previous ?? w.body })} />}

      {editing ? (
        <label className="source">
          Text of the spec
          <textarea rows={28} value={work.body} disabled={busy} spellCheck={false} onChange={(e) => setWork((w) => w && { ...without(w), body: e.target.value })} />
        </label>
      ) : (
        <SpecView spec={spec} changes={changes} />
      )}

      {!editing && (
        <form className="ask" onSubmit={update}>
          {spec.questions.length > 0 && (
            <fieldset disabled={busy}>
              <legend>Open questions</legend>
              {spec.questions.map((q) => (
                <label key={q}>
                  <Inline text={q} />
                  <textarea rows={1} value={work.answers[q] ?? ""} onChange={(e) => set({ answers: { ...work.answers, [q]: e.target.value } })} />
                </label>
              ))}
            </fieldset>
          )}
          <label>
            {spec.questions.length > 0 ? "Anything else to change" : "Ask for a change"}
            <textarea rows={2} value={work.change} disabled={busy} onChange={(e) => set({ change: e.target.value })} />
          </label>
          <div className="actions">
            {running ? <button key="stop" type="button" onClick={stop}>Stop</button> : <button key="send" disabled={busy || (answers.length === 0 && !work.change.trim())}>Update the spec</button>}
            {running && answer && <Progress phase={answer.phase} />}
          </div>
          {answer && <Writing answer={answer} running={running} />}
        </form>
      )}
    </>
  );
}

function Describe(p: { description: string; onChange(s: string): void; answer: Answer | null; running: boolean; onStop(): void; onSend(): void }) {
  return (
    <>
      <h1>New spec</h1>
      <p className="lead">Describe one feature in your own words: who needs it, what they do, what they get. The model asks about what is unclear.</p>
      <form className="card" onSubmit={(e) => { e.preventDefault(); p.onSend(); }}>
        <label>
          Your feature
          <textarea rows={7} value={p.description} disabled={p.running} onChange={(e) => p.onChange(e.target.value)} />
        </label>
        <p className="muted note">The model gets this text, your project's README and the titles of its other specs. Nothing is written to your project yet.</p>
        <div className="actions">
          {p.running ? <button key="stop" type="button" onClick={p.onStop}>Stop</button> : <button key="send" className="primary" disabled={!p.description.trim()}>Write the spec</button>}
          {p.running && p.answer && <Progress phase={p.answer.phase} />}
        </div>
      </form>
      {p.answer && <Writing answer={p.answer} running={p.running} open />}
    </>
  );
}

function ChangeSummary({ changes, busy, onUndo }: { changes: Changes; busy: boolean; onUndo(): void }) {
  const names = (numbers: Iterable<number>) => [...numbers].map((n) => `R${n}`).join(", ");
  const { added, changed, removed, others } = changes;
  const parts = [added.size > 0 && `New: ${names(added)}.`, changed.size > 0 && `Changed: ${names(changed)}.`, others.length > 0 && `Also changed: ${others.join(", ")}.`, removed.length > 0 && "Removed:"].filter(Boolean);
  return (
    <div className="notice changes" role="status">
      <div>
        <p>{parts.length > 0 ? parts.join(" ") : "The model changed nothing but the questions."}</p>
        {removed.length > 0 && <ul>{removed.map((r, i) => <li key={i}><del>{r.number !== undefined && `R${r.number} `}{r.text}</del></li>)}</ul>}
      </div>
      <button disabled={busy} onClick={onUndo}>Undo this change</button>
    </div>
  );
}

function SpecView({ spec, changes }: { spec: Spec; changes: Changes | null }) {
  return (
    <div className="spec">
      {spec.sections.filter((s) => !isQuestions(s)).map((s, i) => (
        <section key={i}>
          <h2>{s.title}</h2>
          {isRequirements(s) ? (
            <ol>
              {spec.requirements.map((r, n) => {
                const mark = r.number === undefined ? "" : changes?.added.has(r.number) ? "New" : changes?.changed.has(r.number) ? "Changed" : "";
                return (
                  <li key={n} className={mark && "marked"}>
                    <span className="number">{r.number === undefined ? "?" : `R${r.number}`}</span>{" "}
                    <span className="text"><Inline text={r.text} /></span>
                    {mark && <span className="tag">{mark}</span>}
                  </li>
                );
              })}
            </ol>
          ) : (
            <p className={isGoal(s) ? "text goal" : "text"}><Inline text={s.text.replace(/^[-*+]\s+/gm, "• ")} /></p>
          )}
        </section>
      ))}
    </div>
  );
}
