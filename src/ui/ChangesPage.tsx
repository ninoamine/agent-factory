import { type FormEvent, useEffect, useState } from "react";
import { parseTasks, type Task } from "../shared/tasks.ts";
import type { ChangedFile, Commit, ProjectChanges, TasksFile } from "../shared/types.ts";
import { api } from "./api.ts";
import { FileDiff } from "./FileDiff.tsx";

const short = (c: Commit): string => c.hash.slice(0, 7);
const subject = (c: Commit): string => c.message.split("\n")[0]!;
const count = (n: number, what: string): string => `${n} ${what}${n === 1 ? "" : "s"}`;

interface About {
  task: Task;
  next: Task | undefined;
  /** Files the task changed. Empty when it was undone, or built before this was kept. */
  paths: string[];
}

/** What changed since the last commit, and a commit of it. With a task, its files and its title are filled in. */
export function ChangesPage({ task }: { task?: { id: string; number: number } }) {
  const [changes, setChanges] = useState<ProjectChanges | null>(null);
  const [about, setAbout] = useState<About | null>(null);
  const [selected, setSelected] = useState<ReadonlySet<string>>(new Set());
  const [message, setMessage] = useState("");
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const [made, setMade] = useState<string>("");

  async function load(first: boolean) {
    const now = await api<ProjectChanges>("GET", "/api/changes");
    let own: ((path: string) => boolean) | undefined;
    if (task) {
      const [file, { paths }] = await Promise.all([
        api<TasksFile>("GET", `/api/specs/${task.id}/tasks`),
        api<{ paths: string[] }>("GET", `/api/specs/${task.id}/tasks/${task.number}/files`),
      ]);
      const tasks = parseTasks(file.body ?? "");
      const found = tasks.find((t) => t.number === task.number);
      if (!found) throw new Error(`There is no saved task T${task.number}.`);
      setAbout({ task: found, next: tasks.find((t) => !t.done), paths });
      if (first) setMessage(`${found.done ? "" : "Undo "}T${found.number}: ${found.title}`);
      if (paths.length > 0) own = (path) => paths.includes(path) || path.startsWith(`specs/${task.id}/`);
    }
    setChanges(now);
    if (!now.repository) return;
    const can = now.files.filter((f) => !f.secret).map((f) => f.path);
    setSelected((before) => new Set(can.filter((p) => (first ? !own || own(p) : before.has(p)))));
  }

  const attempt = async (work: () => Promise<void>) => {
    setSaving(true);
    setError("");
    try {
      await work();
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setSaving(false);
    }
  };
  useEffect(() => void attempt(() => load(true)), []);

  if (!changes) return error ? <p className="notice bad" role="alert">{error}</p> : null;
  if (!changes.repository) {
    return (
      <>
        <h1>Changes</h1>
        <p className="lead">This project is not in a git repository yet, so there is nothing to compare with or to go back to. Run <code>git init</code> in its folder, then reload this page.</p>
      </>
    );
  }

  const { branch, busy, last, tries, files, version } = changes;
  const canCommit = branch !== null && !busy;

  function commit(paths: string[]) {
    void attempt(async () => {
      const { commit } = await api<{ commit: Commit | null }>("POST", "/api/commit", { message, paths, version });
      setMade(commit ? `Committed ${count(paths.length, "file")} as ${short(commit)}, "${subject(commit)}".` : "The temporary commits are gone. Your files are as they were.");
      setMessage("");
      window.scrollTo(0, 0);
      await load(false);
    });
  }

  const toggle = (path: string) => {
    const next = new Set(selected);
    if (!next.delete(path)) next.add(path);
    setSelected(next);
  };
  // Without a record of the task's files, all are in one list.
  const isOwn = (f: ChangedFile) => !task || !about?.paths.length || about.paths.includes(f.path) || f.path.startsWith(`specs/${task.id}/`);
  const own = files.filter(isOwn);
  const others = files.filter((f) => !isOwn(f));
  const row = (f: ChangedFile) => (
    <li key={f.path}>
      <input type="checkbox" checked={selected.has(f.path)} disabled={saving || f.secret || !canCommit} aria-label={`Commit ${f.path}`} onChange={() => toggle(f.path)} />
      {f.shown ? (
        <FileDiff change={f} closed={files.length > 4} />
      ) : (
        <div className="diff plain">
          <code>{f.path}</code>
          <span className="muted">{f.secret ? "Usually holds secrets, so it is not committed here. Add it to .gitignore." : `${f.kind === "added" ? "New file" : f.kind === "deleted" ? "Deleted" : "Changed"}, not shown: it is not text, or it is large`}</span>
        </div>
      )}
    </li>
  );

  return (
    <>
      {task && <p className="back"><a href={`#/spec/${task.id}/tasks/${task.number}`}>T{task.number}{about && ` ${about.task.title}`}</a></p>}
      <div className="title">
        <h1>Changes</h1>
        <span className="tag">{branch ?? "No branch"}</span>
      </div>
      {made && (
        <div className="notice changes" role="status">
          <p>{made}</p>
          {about?.next && task && <a className="button primary" href={`#/spec/${task.id}/tasks/${about.next.number}`}>Next: T{about.next.number}</a>}
          {about?.task.done && !about.next && task && <a className="button primary" href={`#/spec/${task.id}`}>All tasks done: back to the spec</a>}
        </div>
      )}
      <p className="lead">{last ? <>Since <code>{short(last)}</code> {subject(last)}</> : "There is no commit yet."}</p>
      {!canCommit && <p className="notice bad" role="alert">{busy ? `The repository is in the middle of ${busy}. Finish it before you commit here.` : "No branch is checked out. Switch to one before you commit here."}</p>}
      {tries.length > 0 && (
        <details className="covers">
          <summary>Your checks made {count(tries.length, "temporary commit")}, combined when you commit</summary>
          <ul>{tries.map((c) => <li key={c.hash}><code>{short(c)}</code> {subject(c)}</li>)}</ul>
        </details>
      )}

      {files.length === 0 ? (
        <>
          <p className="text nothing">Nothing changed.</p>
          {error && <p className="notice bad" role="alert">{error}</p>}
          {tries.length > 0 && canCommit && <div className="actions"><button disabled={saving} onClick={() => commit([])}>Remove the temporary commits</button></div>}
        </>
      ) : (
        <>
          <form className="commit" onSubmit={(e: FormEvent) => { e.preventDefault(); commit([...selected]); }}>
            <label>
              Message
              <textarea rows={2} value={message} disabled={saving || !canCommit} onChange={(e) => setMessage(e.target.value)} />
            </label>
            {error && <p className="notice bad refused" role="alert">{error}</p>}
            <div className="actions">
              <button className="primary" disabled={saving || !canCommit || selected.size === 0 || !message.trim()}>Commit {count(selected.size, "file")}</button>
              <button type="button" className="quiet" disabled={saving} onClick={() => void attempt(() => load(false))}>Look again</button>
            </div>
          </form>
          {others.length > 0 && own.length > 0 && <h2 className="group">Changed by T{task!.number}</h2>}
          <ul className="changed">{own.map(row)}</ul>
          {others.length > 0 && (
            <>
              <h2 className="group">Also changed</h2>
              <p className="muted">Files that are not selected stay as they are, uncommitted.</p>
              <ul className="changed">{others.map(row)}</ul>
            </>
          )}
        </>
      )}
    </>
  );
}
