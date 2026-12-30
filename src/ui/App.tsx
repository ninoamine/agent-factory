import { useCallback, useEffect, useState } from "react";
import { providerAt } from "../shared/providers.ts";
import type { AppState, Connection, ConnectionStatus } from "../shared/types.ts";
import { api } from "./api.ts";
import { ChangesPage } from "./ChangesPage.tsx";
import { Connect } from "./Connect.tsx";
import { SpecPage } from "./SpecPage.tsx";
import { SpecList } from "./SpecList.tsx";
import { TaskPage } from "./TaskPage.tsx";
import { TasksPage } from "./TasksPage.tsx";
import { TryModel } from "./TryModel.tsx";
import { VerifyPage } from "./VerifyPage.tsx";

/** The page is in the address, so Back and Reload work: #/, #/model, #/new, #/spec/<id>, #/spec/<id>/tasks, #/spec/<id>/tasks/<number>, #/spec/<id>/verify, #/changes, #/changes/<id>/<number of a task>. */
function usePath(): string {
  const [path, setPath] = useState(location.hash.slice(1) || "/");
  useEffect(() => {
    const update = () => {
      setPath(location.hash.slice(1) || "/");
      window.scrollTo(0, 0);
    };
    addEventListener("hashchange", update);
    return () => removeEventListener("hashchange", update);
  }, []);
  return path;
}

export function App() {
  const path = usePath();
  const [state, setState] = useState<AppState | null>(null);
  const [error, setError] = useState("");
  const [status, setStatus] = useState<ConnectionStatus | null>(null);
  const [changing, setChanging] = useState(false);

  useEffect(() => {
    api<AppState>("GET", "/api/state").then(
      (s) => {
        setState(s);
        document.title = `${s.project.name} · agent-factory`;
      },
      (e: Error) => setError(e.message),
    );
  }, []);

  const connection = state?.connection ?? null;
  const check = useCallback(() => {
    if (!connection) return;
    setStatus(null);
    api<ConnectionStatus>("GET", "/api/connection/status").then(setStatus, (e: Error) => setStatus({ ok: false, message: e.message }));
  }, [connection]);
  useEffect(check, [check]);

  if (error) return <p className="page notice bad" role="alert">{error}</p>;
  if (!state) return null;

  const connected = (c: Connection) => {
    setState({ ...state, connection: c });
    setChanging(false);
    location.hash = "/model"; // to see it answer before relying on it
  };
  const [, specId, tasks, task, verify] = /^\/spec\/([^/]+)(?:(\/tasks(?:\/(\d+))?)|(\/verify))?$/.exec(path) ?? [];
  const [changes, changesOf, changesTask] = /^\/changes(?:\/([^/]+)\/(\d+))?$/.exec(path) ?? [];
  const page = !connection || changing ? "connect" : path === "/model" ? "model" : changes ? "changes" : verify ? "verify" : task ? "task" : tasks ? "tasks" : path === "/new" || specId ? "spec" : "specs";

  return (
    <>
      <header className="bar">
        <div className="project">
          <strong>{state.project.name}</strong>
          <span title={state.project.path}>{state.project.path}</span>
        </div>
        {connection && (
          <nav aria-label="Pages">
            <a href="#/" aria-current={page !== "model" && page !== "connect" && page !== "changes" ? "page" : undefined} onClick={() => setChanging(false)}>Specs</a>
            <a href="#/changes" aria-current={page === "changes" ? "page" : undefined} onClick={() => setChanging(false)}>Changes</a>
            <a href="#/model" aria-current={page === "model" || page === "connect" ? "page" : undefined} onClick={() => setChanging(false)}>Model</a>
          </nav>
        )}
        {connection && <ModelChip connection={connection} status={status} />}
      </header>
      <main className="page">
        {status && !status.ok && page !== "connect" && (
          <div className="notice bad" role="alert">
            <p>{status.message}</p>
            <button onClick={check}>Check again</button>
          </div>
        )}
        {page === "connect" && <Connect current={connection} onConnected={connected} onCancel={connection ? () => setChanging(false) : undefined} />}
        {page === "specs" && <SpecList project={state.project.path} />}
        {page === "spec" && <SpecPage key={path} id={specId ?? null} project={state.project.path} />}
        {page === "tasks" && <TasksPage key={path} id={specId!} project={state.project.path} />}
        {page === "task" && <TaskPage key={path} id={specId!} number={Number(task)} project={state.project.path} />}
        {page === "verify" && <VerifyPage key={path} id={specId!} project={state.project.path} />}
        {page === "changes" && <ChangesPage key={path} {...(changesOf && { task: { id: changesOf, number: Number(changesTask) } })} />}
        {page === "model" && connection && (
          <>
            <TryModel key={`${connection.baseUrl} ${connection.model}`} />
            <section className="details">
              <h2>Connected model</h2>
              <dl>
                <dt>Model</dt>
                <dd>{connection.model}</dd>
                <dt>Server</dt>
                <dd>{[providerAt(connection.baseUrl)?.name, connection.baseUrl].filter(Boolean).join(", ")}</dd>
                <dt>Context</dt>
                <dd>{connection.contextLength ? `${connection.contextLength.toLocaleString("en")} tokens` : "Not reported by the server"}</dd>
              </dl>
              <button onClick={() => setChanging(true)}>Change model</button>
            </section>
          </>
        )}
      </main>
    </>
  );
}

function ModelChip({ connection, status }: { connection: Connection; status: ConnectionStatus | null }) {
  const word = status === null ? "Checking" : status.ok ? "Ready" : "Not reachable";
  return (
    <div className={`chip ${status === null ? "" : status.ok ? "good" : "bad"}`} role="status">
      <span className="dot" aria-hidden="true" />
      <span className="model">{connection.model}</span>
      <span>{word}</span>
    </div>
  );
}
