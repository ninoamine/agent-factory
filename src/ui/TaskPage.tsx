import { useEffect, useState, type FormEvent } from "react";
import { parseSpec } from "../shared/spec.ts";
import { parseTasks } from "../shared/tasks.ts";
import type { FileChange, TasksFile } from "../shared/types.ts";
import { api, ask } from "./api.ts";
import { Checks, type CheckResult } from "./Checks.tsx";
import { FileDiff } from "./FileDiff.tsx";
import { Inline } from "./Inline.tsx";
import { useReturn } from "./pages.tsx";
import { Progress, TookOver, useAnswer, Writing } from "./useAnswer.tsx";
import { loadDraft, outdate, settleSaved, storeDraft, wasSent } from "./work.ts";

interface Proposal {
  changes: FileChange[];
  /** What the model says about it, without the files. */
  said: string;
  /** The failed checks it is meant to correct. */
  failure?: string;
}

/** The text around the file blocks. */
const talk = (answer: string): string =>
  answer.replace(/^[\s\S]*<\/think>/, "").replace(/^<(file|edit) path=[\s\S]*?^<\/\1>[ \t]*$/gm, "").replace(/^<delete path=.*$/gm, "").replace(/^<\/?for_the_person>$/gm, "").trim();

const files = (n: number): string => `${n} file${n === 1 ? "" : "s"}`;

export function TaskPage({ id, number, project }: { id: string; number: number; project: string }) {
  const key = `${id}/tasks/${number}`;
  const [file, setFile] = useState<TasksFile | null>(null);
  const [proposal, setProposalState] = useState<Proposal | null>(() => loadDraft(project, key));
  const [written, setWritten] = useState<FileChange[] | null>(null);
  const [note, setNoteState] = useState(() => loadDraft<string>(project, `${key}/note`) ?? "");
  const [result, setResultState] = useState<CheckResult | null>(() => loadDraft(project, `${key}/checks`));
  const [checking, setChecking] = useState(false);
  const [advice, setAdvice] = useState("");
  const [undoing, setUndoing] = useState<FileChange[] | null>(null);
  const [undone, setUndone] = useState(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const { answer, running, start, stop } = useAnswer();

  const setProposal = (p: Proposal | null) => {
    setProposalState(p);
    storeDraft(project, key, p);
  };
  const setNote = (text: string) => {
    setNoteState(text);
    storeDraft(project, `${key}/note`, text || null);
  };
  const setResult = (r: CheckResult | null) => {
    setResultState(r);
    storeDraft(project, `${key}/checks`, r);
  };
  const load = () => api<TasksFile>("GET", `/api/specs/${id}/tasks`).then(setFile, (e: Error) => setError(e.message));
  useEffect(() => void load(), []);
  useReturn(() => {
    void load();
    setNoteState(loadDraft<string>(project, `${key}/note`) ?? ""); // Verify fills it in
  });

  const back = <p className="back"><a href={`#/spec/${id}/tasks`}>Tasks{file && ` of ${parseSpec(file.spec.body).title}`}</a></p>;
  if (!file) return error ? <>{back}<p className="notice bad" role="alert">{error}</p></> : null;
  const tasks = parseTasks(file.body ?? "");
  const task = tasks.find((t) => t.number === number);
  if (!task) return <>{back}<p className="notice bad" role="alert">There is no saved task T{number}.</p></>;

  const requirements = parseSpec(file.spec.body).requirements.filter((r) => r.number !== undefined && task.covers.includes(r.number));
  const approved = file.spec.status !== "draft";
  const next = tasks.find((t) => !t.done);
  const later = tasks.filter((t) => t.done && t.number > number);
  const onward = next ? <a className="button plain" href={`#/spec/${id}/tasks/${next.number}`}>Next: T{next.number}</a> : <a className="button plain" href={`#/spec/${id}`}>All tasks done: back to the spec</a>;
  const busy = running || saving || checking;
  const again = task.done || proposal !== null;
  const failure = proposal ? proposal.failure : result?.failure;
  const canAsk = !again || note.trim() !== "" || (!proposal && Boolean(failure?.trim()));

  function build(e: FormEvent) {
    e.preventDefault();
    setError("");
    setWritten(null);
    setAdvice("");
    setUndone(false);
    let text = "";
    void start(
      (signal, onEvent) =>
        ask(`/api/specs/${id}/tasks/${number}/build`, { note, ...(failure && { failure }), ...(proposal && { changes: proposal.changes }) }, signal, (event) => {
          if (event.type === "text") text += event.text;
          else if (event.type === "read") text = "";
          onEvent(event);
        }),
      {
        changes: (changes) => {
          setProposal({ changes, said: talk(text), ...(failure && { failure }) });
          if (wasSent(project, `${key}/note`, note)) setNote("");
        },
        advice: setAdvice,
      },
    );
  }

  const accept = () =>
    save(async () => {
      const now = await api<TasksFile>("POST", `/api/specs/${id}/tasks/${number}/accept`, { changes: proposal!.changes });
      outdate(project, id, task!.covers);
      setFile(now);
      setWritten(proposal!.changes);
      setProposal(null);
      setResult(null);
      window.scrollTo(0, 0);
      await settleSaved(project, now.spec);
    });

  async function save(work: () => Promise<void>) {
    setSaving(true);
    setError("");
    try {
      await work();
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setSaving(false);
    }
  }

  const showUndo = () => save(async () => setUndoing((await api<{ changes: FileChange[] }>("GET", `/api/specs/${id}/tasks/${number}/undo`)).changes));

  const undo = () =>
    save(async () => {
      setFile(await api<TasksFile>("POST", `/api/specs/${id}/tasks/${number}/undo`, { changes: undoing }));
      outdate(project, id, task!.covers);
      setUndoing(null);
      setUndone(true);
      setWritten(null);
      setResult(null);
      setAdvice("");
      window.scrollTo(0, 0);
    });

  return (
    <>
      {back}
      <div className="title">
        <h1>T{task.number} {task.title}</h1>
        {task.done && <span className="tag done">Done</span>}
      </div>
      {!approved && <p className="notice bad" role="alert">The spec is a draft again. Approve it to go on with its tasks.</p>}

      {written && (
        <div className="notice changes" role="status">
          <div>
            <p>Written to your project. Run your checks below before you go on.</p>
            <ul>{written.map((c) => <li key={c.path}><code>{c.path}</code>{c.after === null && " deleted"}</li>)}</ul>
          </div>
          {onward}
        </div>
      )}

      <p className="task-text"><Inline text={task.text} /></p>
      {requirements.length > 0 && (
        <details className="covers">
          <summary>Covers {requirements.map((r) => `R${r.number}`).join(", ")}</summary>
          <div className="spec">
            <ol>{requirements.map((r) => <li key={r.number}><span className="number">R{r.number}</span>{" "}<span className="text"><Inline text={r.text} /></span></li>)}</ol>
          </div>
        </details>
      )}

      {answer?.phase === "done" && <TookOver answer={answer} />}
      {proposal && !running && (
        <section className="proposal">
          <h2>Proposed changes in {files(proposal.changes.length)}</h2>
          {proposal.said && <p className="text"><Inline text={proposal.said} /></p>}
          {proposal.changes.map((c) => <FileDiff key={c.path} change={c} />)}
          {error && <p className="notice bad" role="alert">{error}</p>}
          <div className="actions">
            <button className="primary" disabled={busy || !approved} onClick={() => void accept()}>Accept and write {files(proposal.changes.length)}</button>
            <button className="quiet" disabled={busy} onClick={() => { setProposal(null); setError(""); }}>Discard</button>
          </div>
        </section>
      )}

      {undone && (
        <p className="notice changes" role="status">T{task.number} is undone, and to do again. Commits are left as they are: see <a href="#/changes">Changes</a>.</p>
      )}
      {undoing && (
        <section className="proposal">
          <h2>Undo T{task.number}</h2>
          <p className="text">
            {undoing.length > 0 ? "This puts the files back as they were before the task. What you or later tasks changed in them stays." : "The files are already as they were before the task."}
            {later.length > 0 && ` ${later.map((t) => `T${t.number}`).join(", ")} may need what this task built.`}
          </p>
          {undoing.map((c) => <FileDiff key={c.path} change={c} />)}
          {error && <p className="notice bad" role="alert">{error}</p>}
          <div className="actions">
            <button className="primary" disabled={busy} onClick={() => void undo()}>{undoing.length > 0 ? `Undo and write ${files(undoing.length)}` : "Mark as to do"}</button>
            <button className="quiet" disabled={busy} onClick={() => { setUndoing(null); setError(""); }}>Cancel</button>
          </div>
        </section>
      )}
      {task.done && !proposal && !undoing && (
        <Checks result={result} onResult={(r) => { setResult(r); setAdvice(""); }} onRunning={setChecking} disabled={running || saving}>
          <a className="button primary" href={`#/changes/${id}/${task.number}`}>Commit T{task.number}</a>
          {!written && onward}
        </Checks>
      )}
      {advice && (
        <div className="notice changes" role="status">
          <div>
            <p>The model says a change in the files cannot fix this. It needs you:</p>
            <p className="text"><Inline text={advice} /></p>
          </div>
        </div>
      )}

      {approved && !undoing && (
        <form className="ask" onSubmit={build}>
          <label>
            {proposal ? "What should be different" : task.done ? (failure ? "Anything to add about the failure (optional)" : "What is wrong or missing") : "Anything to add (optional)"}
            <textarea rows={again ? 4 : 2} value={note} disabled={busy} onChange={(e) => setNote(e.target.value)} placeholder={task.done && !failure ? "For example, something that does not work as the spec says" : ""} />
          </label>
          {!proposal && result?.failure !== undefined && (
            <details className="sent">
              <summary>What the model gets of the failure</summary>
              <textarea aria-label="Output for the model" rows={12} value={result.failure} disabled={busy} spellCheck={false} onChange={(e) => setResult({ ...result, failure: e.target.value })} />
              <p className="muted note">Remove anything the model should not see.</p>
            </details>
          )}
          {!again && <p className="muted note">The model gets the spec, the tasks and your project's files, without the ones git ignores or that usually hold secrets. You see every change before it is written.</p>}
          <div className="actions">
            {running ? (
              <button key="stop" type="button" onClick={stop}>Stop</button>
            ) : (
              <button key="go" className={!again || (failure && !proposal) ? "primary" : undefined} disabled={busy || !canAsk}>{proposal ? "Change the proposal" : task.done ? "Correct the task" : "Build this task"}</button>
            )}
            {task.done && !proposal && !running && <button type="button" className="quiet" disabled={busy} onClick={() => void showUndo()}>Undo this task</button>}
            {running && answer && <Progress phase={answer.phase} />}
          </div>
          {error && !proposal && <p className="notice bad" role="alert">{error}</p>}
          {running && answer?.retry && <p className="muted">The first answer could not be used, so the model tries once more: {answer.retry}</p>}
          {answer?.files && (
            <details className="covers">
              <summary>The model was given {files(answer.files.length)}</summary>
              <ul>{answer.files.map((f) => <li key={f}><code>{f}</code></li>)}</ul>
            </details>
          )}
          {running && answer && <BeingWritten text={answer.text} />}
          {answer && <Writing answer={answer} running={running} />}
        </form>
      )}
    </>
  );
}

/** Names the files while the model writes them. */
function BeingWritten({ text }: { text: string }) {
  const paths = [...text.matchAll(/^<(?:file|edit|delete) path=["']([^"'\n]+)["']/gm)].map((m) => m[1]!);
  if (paths.length === 0) return null;
  return <ul className="writing">{[...new Set(paths)].map((p) => <li key={p}><code>{p}</code></li>)}</ul>;
}
