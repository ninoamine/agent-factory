import { useEffect, useState } from "react";
import { providerAt } from "../shared/providers.ts";
import type { AppState, Connection, ConnectionStatus, Role } from "../shared/types.ts";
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

/** Whether a model can be reached. null while it is being checked. */
function useStatus(connection: Connection | null, path: string) {
  const [status, setStatus] = useState<ConnectionStatus | null>(null);
  const [asked, setAsked] = useState(0);
  useEffect(() => {
    setStatus(null);
    if (!connection) return;
    let current = true;
    const show = (s: ConnectionStatus) => void (current && setStatus(s));
    api<ConnectionStatus>("GET", path).then(show, (e: Error) => show({ ok: false, message: e.message }));
    return () => void (current = false);
  }, [connection, path, asked]);
  return { status, check: () => setAsked((n) => n + 1) };
}

export function App() {
  const path = usePath();
  const [state, setState] = useState<AppState | null>(null);
  const [error, setError] = useState("");
  const [changing, setChanging] = useState<Role | null>(null);
  /** The model connected last, to try first. */
  const [latest, setLatest] = useState<Role>("thinking");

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
  const coding = state?.coding ?? null;
  const thinkingState = useStatus(connection, "/api/connection/status");
  const codingState = useStatus(coding, "/api/coding/status");

  if (error) return <p className="page notice bad" role="alert">{error}</p>;
  if (!state) return null;

  const connected = (c: Connection) => {
    const role = changing ?? "thinking";
    setState({ ...state, [role === "coding" ? "coding" : "connection"]: c });
    setLatest(role);
    setChanging(null);
    location.hash = "/model"; // to see it answer before relying on it
  };
  const [, specId, tasks, task, verify] = /^\/spec\/([^/]+)(?:(\/tasks(?:\/(\d+))?)|(\/verify))?$/.exec(path) ?? [];
  const [changes, changesOf, changesTask] = /^\/changes(?:\/([^/]+)\/(\d+))?$/.exec(path) ?? [];
  const page = !connection || changing ? "connect" : path === "/model" ? "model" : changes ? "changes" : verify ? "verify" : task ? "task" : tasks ? "tasks" : path === "/new" || specId ? "spec" : "specs";

  /** The models this page is about: only the coding model builds tasks. */
  const models = [
    { role: "thinking" as const, connection, ...thinkingState },
    { role: "coding" as const, connection: coding, ...codingState },
  ].filter((m) => m.connection && (page === "model" || !coding || (m.role === "coding") === (page === "task")));

  const forget = () => api("DELETE", "/api/coding").then(() => { setState({ ...state, coding: null }); setLatest("thinking"); }, (e: Error) => setError(e.message));

  return (
    <>
      <header className="bar">
        <div className="project">
          <strong>{state.project.name}</strong>
          <span title={state.project.path}>{state.project.path}</span>
        </div>
        {connection && (
          <nav aria-label="Pages">
            <a href="#/" aria-current={page !== "model" && page !== "connect" && page !== "changes" ? "page" : undefined} onClick={() => setChanging(null)}>Specs</a>
            <a href="#/changes" aria-current={page === "changes" ? "page" : undefined} onClick={() => setChanging(null)}>Changes</a>
            <a href="#/model" aria-current={page === "model" || page === "connect" ? "page" : undefined} onClick={() => setChanging(null)}>Model</a>
          </nav>
        )}
        {models.length > 0 && <div className="chips">{models.map((m) => <ModelChip key={m.role} label={coding ? NAMES[m.role] : ""} connection={m.connection!} status={m.status} />)}</div>}
      </header>
      <main className="page">
        {page !== "connect" && models.map((m) => m.status && !m.status.ok && (
          <div key={m.role} className="notice bad" role="alert">
            <p>{coding && `${NAMES[m.role]} model: `}{m.status.message}</p>
            <button onClick={m.check}>Check again</button>
          </div>
        ))}
        {page === "connect" && <Connect key={changing} role={changing ?? "thinking"} current={changing === "coding" ? coding : connection} other={changing === "coding" ? connection : coding} onConnected={connected} onCancel={connection ? () => setChanging(null) : undefined} />}
        {page === "specs" && <SpecList project={state.project.path} />}
        {page === "spec" && <SpecPage key={path} id={specId ?? null} project={state.project.path} />}
        {page === "tasks" && <TasksPage key={path} id={specId!} project={state.project.path} />}
        {page === "task" && <TaskPage key={path} id={specId!} number={Number(task)} project={state.project.path} />}
        {page === "verify" && <VerifyPage key={path} id={specId!} project={state.project.path} />}
        {page === "changes" && <ChangesPage key={path} {...(changesOf && { task: { id: changesOf, number: Number(changesTask) } })} />}
        {page === "model" && connection && (
          <>
            <TryModel key={`${connection.baseUrl} ${connection.model} ${coding?.baseUrl} ${coding?.model}`} models={coding && { thinking: connection.model, coding: coding.model }} first={latest} />
            <section className="details">
              <h2>Thinking model</h2>
              <p className="muted">Writes specs, splits them into tasks and verifies the code.</p>
              <Details connection={connection} />
              <button onClick={() => setChanging("thinking")} aria-label="Change the thinking model">Change model</button>
            </section>
            <section className="details">
              <h2>Coding model</h2>
              <p className="muted">Builds and corrects the tasks.{!coding && " The thinking model does this too, unless you choose another one."}</p>
              {coding && <Details connection={coding} />}
              <div className="actions">
                <button onClick={() => setChanging("coding")} aria-label={coding ? "Change the coding model" : undefined}>{coding ? "Change model" : "Choose a coding model"}</button>
                {coding && <button className="quiet" onClick={() => void forget()}>Use the thinking model for coding too</button>}
              </div>
            </section>
          </>
        )}
      </main>
    </>
  );
}

const NAMES: Record<Role, string> = { thinking: "Thinking", coding: "Coding" };

function Details({ connection }: { connection: Connection }) {
  return (
    <dl>
      <dt>Model</dt>
      <dd>{connection.model}</dd>
      <dt>Server</dt>
      <dd>{[providerAt(connection.baseUrl)?.name, connection.baseUrl].filter(Boolean).join(", ")}</dd>
      <dt>Context</dt>
      <dd>{connection.contextLength ? `${connection.contextLength.toLocaleString("en")} tokens` : "Not reported by the server"}</dd>
    </dl>
  );
}

function ModelChip({ label, connection, status }: { label: string; connection: Connection; status: ConnectionStatus | null }) {
  const word = status === null ? "Checking" : status.ok ? "Ready" : "Not reachable";
  return (
    <div className={`chip ${status === null ? "" : status.ok ? "good" : "bad"}`} role="status">
      <span className="dot" aria-hidden="true" />
      {label && <span className="muted">{label}</span>}
      <span className="model">{connection.model}</span>
      <span>{word}</span>
    </div>
  );
}
