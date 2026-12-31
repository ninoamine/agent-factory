import { useEffect, useState, type FormEvent } from "react";
import { parseSpec } from "../shared/spec.ts";
import { parseTasks, taskProblems, uncovered } from "../shared/tasks.ts";
import type { TasksFile } from "../shared/types.ts";
import { api, ask } from "./api.ts";
import { Inline } from "./Inline.tsx";
import { useReturn } from "./pages.tsx";
import { Progress, TookOver, useAnswer, Writing } from "./useAnswer.tsx";
import { loadDraft, settleSaved, storeDraft, wasSent } from "./work.ts";

interface Draft {
  body: string;
  /** The version of the file this started from. */
  version: string | null;
  /** The body before the model's last change. */
  previous?: string;
}

const names = (letter: string, numbers: number[]): string => numbers.map((n) => `${letter}${n}`).join(", ");

export function TasksPage({ id, project }: { id: string; project: string }) {
  const [file, setFile] = useState<TasksFile | null>(null);
  const [draft, setDraftState] = useState<Draft | null>(() => loadDraft(project, `${id}/tasks`));
  const [change, setChangeState] = useState(() => loadDraft<string>(project, `${id}/tasks/change`) ?? "");
  const [editing, setEditing] = useState(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const { answer, running, start, stop } = useAnswer();

  const setDraft = (d: Draft | null) => {
    setDraftState(d);
    storeDraft(project, `${id}/tasks`, d);
  };
  const setChange = (text: string) => {
    setChangeState(text);
    storeDraft(project, `${id}/tasks/change`, text || null);
  };
  const load = () => api<TasksFile>("GET", `/api/specs/${id}/tasks`).then(setFile, (e: Error) => setError(e.message));
  useEffect(() => void load(), []);
  useReturn(() => {
    void load();
    setChangeState(loadDraft<string>(project, `${id}/tasks/change`) ?? ""); // Verify fills it in
  });

  if (!file) return error ? <p className="notice bad" role="alert">{error}</p> : null;

  const spec = parseSpec(file.spec.body);
  const approved = file.spec.status !== "draft";
  const body = draft?.body ?? file.body;
  const version = draft ? draft.version : file.version;
  const tasks = parseTasks(body ?? "");
  const missing = body === null ? [] : uncovered(spec, tasks);
  const wrong = body === null ? [] : taskProblems(tasks);
  const next = tasks.find((t) => !t.done);
  const busy = running || saving;

  function split(e?: FormEvent) {
    e?.preventDefault();
    setError("");
    setEditing(false);
    void start((signal, onEvent) => ask(`/api/specs/${id}/tasks/draft`, { ...(body !== null && { body, change }) }, signal, onEvent), {
      document: (text) => {
        setDraft({ body: text, version, ...(body !== null && { previous: body }) });
        if (wasSent(project, `${id}/tasks/change`, change)) setChange("");
      },
    });
  }

  async function save() {
    setSaving(true);
    setError("");
    try {
      const now = await api<TasksFile>("PUT", `/api/specs/${id}/tasks`, { body, version });
      setFile({ ...now, spec: await settleSaved(project, now.spec) });
      setDraft(null);
      setEditing(false);
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setSaving(false);
    }
  }

  function discard() {
    setDraft(null);
    setEditing(false);
    setError("");
    void load();
  }

  const done = tasks.filter((t) => t.done).length;
  return (
    <>
      <p className="back"><a href={`#/spec/${id}`}>{spec.title}</a></p>
      <div className="title">
        <h1>Tasks</h1>
        {body !== null && <span className="tag">{draft ? "Not saved" : `${done} of ${tasks.length} done`}</span>}
      </div>
      {!approved && <p className="notice bad" role="alert">The spec is a draft again. Approve it to go on with its tasks.</p>}
      {approved && file.stale && !draft && (
        <div className="notice changes" role="status">
          <p>The spec changed after these tasks were saved.</p>
          <button disabled={busy} onClick={() => split()}>Update the tasks</button>
        </div>
      )}
      {answer?.phase === "done" && <TookOver answer={answer} />}
      {error && <p className="notice bad" role="alert">{error}</p>}

      {body === null ? (
        <>
          <p className="lead">The model splits the spec into small tasks, to build and check one at a time. It gets the spec and the names of the files in your project.</p>
          <div className="actions">
            {running ? <button key="stop" onClick={stop}>Stop</button> : <button key="go" className="primary" disabled={!approved} onClick={() => split()}>Split into tasks</button>}
            {running && answer && <Progress phase={answer.phase} />}
          </div>
          {answer && <Writing answer={answer} running={running} open />}
        </>
      ) : (
        <>
          <div className="actions">
            {draft && <button className="primary" disabled={busy || wrong.length > 0} onClick={() => void save()}>Save tasks</button>}
            {!draft && next && approved && <a className="button primary" href={`#/spec/${id}/tasks/${next.number}`}>{done === 0 ? "Start" : "Continue"} with T{next.number}</a>}
            {!draft && !next && tasks.length > 0 && <a className="button primary" href={`#/spec/${id}`}>All tasks done: back to the spec</a>}
            <button disabled={busy} onClick={() => setEditing(!editing)}>{editing ? "Done editing" : "Edit text"}</button>
            {draft?.previous !== undefined && <button disabled={busy} onClick={() => setDraft(draft.previous === file.body ? null : { body: draft.previous!, version })}>Undo this change</button>}
            {draft && <button className="quiet" disabled={busy} onClick={discard}>{file.body === null ? "Start over" : "Discard changes"}</button>}
          </div>
          {(wrong.length > 0 || missing.length > 0) && (
            <ul className="blocking">
              {wrong.map((w) => <li key={w}>{w}</li>)}
              {missing.length > 0 && <li>No task covers {names("R", missing)}.</li>}
            </ul>
          )}
          {editing ? (
            <label className="source">
              Text of the tasks
              <textarea rows={28} value={body} disabled={busy} spellCheck={false} onChange={(e) => setDraft({ body: e.target.value, version })} />
            </label>
          ) : (
            <ol className="tasks">
              {tasks.map((t, i) => (
                <li key={i} className={t.done ? "done" : undefined}>
                  <span className="number">T{t.number}</span>{" "}
                  <div>
                    <h2>{draft ? t.title : <a href={`#/spec/${id}/tasks/${t.number}`}>{t.title}</a>}</h2>
                    <p className="text"><Inline text={t.text} /></p>
                    <p className="muted">{t.covers.length > 0 ? `Covers ${names("R", t.covers)}` : "Covers no requirement"}</p>
                  </div>
                  {t.done && <span className="tag done">Done</span>}
                </li>
              ))}
            </ol>
          )}
          {!editing && approved && (
            <form className="ask" onSubmit={split}>
              <label>
                Ask for a change
                <textarea rows={2} value={change} disabled={busy} onChange={(e) => setChange(e.target.value)} />
              </label>
              <div className="actions">
                {running ? <button key="stop" type="button" onClick={stop}>Stop</button> : <button key="send" disabled={busy || !change.trim()}>Update the tasks</button>}
                {running && answer && <Progress phase={answer.phase} />}
              </div>
              {answer && <Writing answer={answer} running={running} />}
            </form>
          )}
        </>
      )}
    </>
  );
}
