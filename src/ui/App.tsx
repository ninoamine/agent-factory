import { useCallback, useEffect, useState } from "react";
import { providerAt } from "../shared/providers.ts";
import type { AppState, Connection, ConnectionStatus } from "../shared/types.ts";
import { api } from "./api.ts";
import { Connect } from "./Connect.tsx";
import { TryModel } from "./TryModel.tsx";

export function App() {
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
  };

  return (
    <>
      <header className="bar">
        <div className="project">
          <strong>{state.project.name}</strong>
          <span title={state.project.path}>{state.project.path}</span>
        </div>
        {connection && <ModelChip connection={connection} status={status} />}
      </header>
      <main className="page">
        {!connection || changing ? (
          <Connect current={connection} onConnected={connected} onCancel={connection ? () => setChanging(false) : undefined} />
        ) : (
          <>
            {status && !status.ok && (
              <div className="notice bad" role="alert">
                <p>{status.message}</p>
                <button onClick={check}>Check again</button>
              </div>
            )}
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
