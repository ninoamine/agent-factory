import { useEffect, useState } from "react";
import { providerAt } from "../shared/providers.ts";
import { type AppState, backupOf, type Connection, type ConnectionStatus, type Role, sameModel, type Slot } from "../shared/types.ts";
import { api } from "./api.ts";
import { ChangesPage } from "./ChangesPage.tsx";
import { Connect } from "./Connect.tsx";
import logo from "./logo.svg";
import { NAMES } from "./names.ts";
import { Pages, useKept } from "./pages.tsx";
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

/** The page at an address. */
function pageAt(path: string) {
  const [, specId, tasks, task, verify] = /^\/spec\/([^/]+)(?:(\/tasks(?:\/(\d+))?)|(\/verify))?$/.exec(path) ?? [];
  const [changes, changesOf, changesTask] = /^\/changes(?:\/([^/]+)\/(\d+))?$/.exec(path) ?? [];
  const page = path === "/model" ? "model" : changes ? "changes" : verify ? "verify" : task ? "task" : tasks ? "tasks" : path === "/new" || specId ? "spec" : "specs";
  return { page, specId, task: Number(task), ...(changesOf && { changesOf: { id: changesOf, number: Number(changesTask) } }) } as const;
}

/** The name of a page that has work going on. */
function nameOf(path: string): string {
  const { page, specId, task } = pageAt(path);
  if (page === "model") return "Test message";
  if (!specId) return "New spec";
  return `${page === "task" ? `T${task}` : page === "tasks" ? "Tasks" : page === "verify" ? "Verify" : "Spec"} of ${specId}`;
}

/** Whether a model can be reached. null while it is being checked. */
function useStatus(state: AppState | null, slot: Slot) {
  const connection = state?.models[slot] ?? null;
  const [status, setStatus] = useState<ConnectionStatus | null>(null);
  const [asked, setAsked] = useState(0);
  useEffect(() => {
    setStatus(null);
    if (!connection) return;
    let current = true;
    const show = (s: ConnectionStatus) => void (current && setStatus(s));
    api<ConnectionStatus>("GET", `/api/models/${slot}/status`).then(show, (e: Error) => show({ ok: false, message: e.message }));
    return () => void (current = false);
  }, [connection, slot, asked]);
  return { slot, connection, status, check: () => setAsked((n) => n + 1) };
}

export function App() {
  const path = usePath();
  const [state, setState] = useState<AppState | null>(null);
  const [error, setError] = useState("");
  const [changing, setChanging] = useState<Slot | null>(null);
  /** The model connected last, to try first. */
  const [latest, setLatest] = useState<Slot>("thinking");
  const at = state && (!state.models.thinking || changing) ? "connect" : path;
  const { doing, onRunning } = useKept(at);

  useEffect(() => {
    api<AppState>("GET", "/api/state").then(
      (s) => {
        setState(s);
        document.title = `${s.project.name} · agent-factory`;
      },
      (e: Error) => setError(e.message),
    );
  }, []);

  const all = {
    thinking: useStatus(state, "thinking"),
    coding: useStatus(state, "coding"),
    thinkingBackup: useStatus(state, "thinkingBackup"),
    codingBackup: useStatus(state, "codingBackup"),
  };

  if (error) return <p className="page notice bad" role="alert">{error}</p>;
  if (!state) return null;

  const { models } = state;
  const connected = (c: Connection) => {
    const slot = changing ?? "thinking";
    setState({ ...state, models: { ...state.models, [slot]: c } });
    setLatest(slot);
    setChanging(null);
    location.hash = "/model"; // to see it answer before relying on it
  };
  const page = at === "connect" ? "connect" : pageAt(path).page;
  const elsewhere = Object.keys(doing).filter((p) => p !== at);

  /** The models this page is about: only the coding model builds tasks. */
  const role: Role = models.coding && page === "task" ? "coding" : "thinking";
  const used = (page === "model" ? Object.values(all) : [all[role]]).filter((m) => m.connection);
  /** What happens when the model of a page cannot be reached. */
  const instead = (slot: Slot): string => {
    if (slot !== "thinking" && slot !== "coding") return "";
    const backup = all[backupOf(slot)];
    if (!backup.connection || sameModel(backup.connection, models[slot]!)) return "";
    return backup.status?.ok === false ? ` Its backup ${backup.connection.model} cannot be reached either.` : ` Until then, its backup ${backup.connection.model} takes over.`;
  };

  const remove = (slot: Slot) =>
    api("DELETE", `/api/models/${slot}`).then(() => {
      setState({ ...state, models: { ...models, [slot]: null, ...(slot === "coding" && { codingBackup: null }) } });
      setLatest("thinking");
    }, (e: Error) => setError(e.message));

  const project = state.project.path;
  const render = (path: string) => {
    if (path === "connect") return <Connect key={changing} slot={changing ?? "thinking"} models={models} onConnected={connected} onCancel={models.thinking ? () => setChanging(null) : undefined} />;
    const { page, specId, task, changesOf } = pageAt(path);
    if (page === "specs") return <SpecList project={project} />;
    if (page === "spec") return <SpecPage id={specId ?? null} project={project} />;
    if (page === "tasks") return <TasksPage id={specId!} project={project} />;
    if (page === "task") return <TaskPage id={specId!} number={task} project={project} />;
    if (page === "verify") return <VerifyPage id={specId!} project={project} />;
    if (page === "changes") return <ChangesPage {...(changesOf && { task: changesOf })} />;
    if (!models.thinking) return null;
    return (
      <>
        <h1>Model</h1>
        <TryModel key={Object.values(models).map((m) => `${m?.baseUrl} ${m?.model}`).join()} models={models} first={latest} />
        <section className="card">
          <h2>Thinking model</h2>
          <p className="muted">Writes specs, splits them into tasks and verifies the code.</p>
          <Details connection={models.thinking} />
          <button onClick={() => setChanging("thinking")} aria-label="Change the thinking model">Change model</button>
          <Backup of="thinking" state={state} onChoose={setChanging} onRemove={remove} />
        </section>
        <section className="card">
          <h2>Coding model</h2>
          <p className="muted">Builds and corrects the tasks.{!models.coding && " The thinking model does this too, unless you choose another one."}</p>
          {models.coding && <Details connection={models.coding} />}
          <div className="actions">
            <button onClick={() => setChanging("coding")} aria-label={models.coding ? "Change the coding model" : undefined}>{models.coding ? "Change model" : "Choose a coding model"}</button>
            {models.coding && <button className="quiet" onClick={() => void remove("coding")}>Use the thinking model for coding too</button>}
          </div>
          {models.coding && <Backup of="coding" state={state} onChoose={setChanging} onRemove={remove} />}
        </section>
      </>
    );
  };

  return (
    <>
      <header className="side">
        <a className="brand" href="#/" onClick={() => setChanging(null)}><img src={logo} alt="" />agent-factory</a>
        <div className="project" title={state.project.path}>
          <span className="side-label">Project</span>
          <strong>{state.project.name}</strong>
        </div>
        {models.thinking && (
          <nav aria-label="Pages">
            <a href="#/" aria-current={page !== "model" && page !== "connect" && page !== "changes" ? "page" : undefined} onClick={() => setChanging(null)}>Specs</a>
            <a href="#/changes" aria-current={page === "changes" ? "page" : undefined} onClick={() => setChanging(null)}>Changes</a>
            <a href="#/model" aria-current={page === "model" || page === "connect" ? "page" : undefined} onClick={() => setChanging(null)}>Model</a>
          </nav>
        )}
        {elsewhere.length > 0 && (
          <div className="doing" role="status">
            <span className="side-label">In progress</span>
            {elsewhere.map((p) => <a key={p} href={`#${p}`} className={doing[p]} onClick={() => setChanging(null)}>{nameOf(p)} <span>{doing[p] === "running" ? "running" : "finished"}</span></a>)}
          </div>
        )}
        {used.length > 0 && (
          <div className="chips">
            <span className="side-label">{used.length > 1 ? "Models" : "Model"}</span>
            {used.filter((m) => m.slot === "thinking" || m.slot === "coding").map((m) => <ModelChip key={m.slot} label={models.coding ? NAMES[m.slot] : ""} connection={m.connection!} status={m.status} />)}
          </div>
        )}
      </header>
      <main className="page">
        {page !== "connect" && used.map((m) => m.status && !m.status.ok && (
          <div key={m.slot} className="notice bad" role="alert">
            <p>{used.length > 1 && `${NAMES[m.slot]}: `}{m.status.message}{instead(m.slot)}</p>
            <button onClick={m.check}>Check again</button>
          </div>
        ))}
        <Pages current={at} doing={doing} onRunning={onRunning} render={render} />
      </main>
    </>
  );
}

/** The model that takes over when the one of this role fails. */
function Backup({ of, state, onChoose, onRemove }: { of: Role; state: AppState; onChoose(slot: Slot): void; onRemove(slot: Slot): Promise<void> }) {
  const slot = backupOf(of);
  const backup = state.models[slot];
  return (
    <div className="backup">
      <h3>Backup</h3>
      {backup ? (
        <p>
          <span className="model">{backup.model}</span> <span className="muted">{providerAt(backup.baseUrl)?.name ?? backup.baseUrl}</span>
        </p>
      ) : (
        <p className="muted">None. If this model gives an error, does not answer, or gives an answer that cannot be used, a backup can take over.</p>
      )}
      {backup && sameModel(backup, state.models[of]!) && <p className="muted">This is the same model, so it cannot take over. Choose another one.</p>}
      <div className="actions">
        <button onClick={() => onChoose(slot)} aria-label={`${backup ? "Change the" : "Choose a"} backup for ${of}`}>{backup ? "Change backup" : "Choose a backup"}</button>
        {backup && <button className="quiet" onClick={() => void onRemove(slot)} aria-label={`Remove the backup for ${of}`}>Remove</button>}
      </div>
    </div>
  );
}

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
      <span className="model">{connection.model}</span>
      <span className="state">{label && `${label}, `}{label ? word.toLowerCase() : word}</span>
    </div>
  );
}
