import { useCallback, useEffect, useState, type FormEvent } from "react";
import type { Connection, FoundServer } from "../shared/types.ts";
import { api } from "./api.ts";

interface Props {
  current: Connection | null;
  onConnected(c: Connection): void;
  onCancel: (() => void) | undefined;
}

export function Connect({ current, onConnected, onCancel }: Props) {
  const [servers, setServers] = useState<FoundServer[] | null>(null);
  const [searching, setSearching] = useState(false);
  const [error, setError] = useState("");

  const search = useCallback(async () => {
    setSearching(true);
    setError("");
    try {
      setServers((await api<{ servers: FoundServer[] }>("POST", "/api/find")).servers);
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setSearching(false);
    }
  }, []);
  useEffect(() => void search(), [search]);

  return (
    <>
      <div className="title">
        <h1>{current ? "Change model" : "Connect a model"}</h1>
        {onCancel && <button onClick={onCancel}>Cancel</button>}
      </div>
      <p className="lead">agent-factory works with a model running on this computer, so it costs nothing to use.</p>

      <section>
        <div className="title">
          <h2>On this computer</h2>
          <button onClick={() => void search()} disabled={searching}>{searching ? "Looking…" : "Look again"}</button>
        </div>
        {error && <p className="notice bad" role="alert">{error}</p>}
        {servers?.map((s) => <Server key={s.baseUrl} server={s} current={current} onConnected={onConnected} />)}
        {servers?.length === 0 && <StartColibri />}
      </section>

      <OtherAddress current={current} onConnected={onConnected} />
    </>
  );
}

function Server({ server, apiKey, current, onConnected }: { server: FoundServer; apiKey?: string; current: Connection | null; onConnected(c: Connection): void }) {
  const [busy, setBusy] = useState("");
  const [error, setError] = useState("");

  async function use(model: string) {
    setBusy(model);
    setError("");
    try {
      onConnected(await api<Connection>("PUT", "/api/connection", { baseUrl: server.baseUrl, model, apiKey }));
    } catch (e) {
      setError((e as Error).message);
      setBusy("");
    }
  }

  return (
    <div className="server">
      <p className="server-name">
        <strong>{server.name}</strong> <code>{server.baseUrl}</code>
      </p>
      {server.models.length === 0 && <p>This server is running but offers no model. Load one there, then look again.</p>}
      <ul>
        {server.models.map((m) => {
          const inUse = current?.baseUrl === server.baseUrl && current.model === m.id;
          return (
            <li key={m.id}>
              <span className="model">{m.id}</span>
              {m.contextLength && <span className="muted">{m.contextLength.toLocaleString("en")} tokens of context</span>}
              {inUse && <span className="muted">In use</span>}
              <button className="primary" disabled={busy !== ""} onClick={() => void use(m.id)} aria-label={`Connect ${m.id}`}>
                {busy === m.id ? "Connecting…" : "Connect"}
              </button>
            </li>
          );
        })}
      </ul>
      {error && <p className="notice bad" role="alert">{error}</p>}
    </div>
  );
}

function StartColibri() {
  return (
    <div className="empty">
      <p>No model server is running here yet. With colibri, a free one:</p>
      <ol>
        <li>
          <a href="https://github.com/JustVugg/colibri#the-one-step-way" target="_blank" rel="noreferrer">Get colibri</a> and run <code>./start-here.sh</code>, or <code>START-HERE.bat</code> on Windows.
        </li>
        <li>Pick a model that fits your computer. The setup suggests one and downloads it.</li>
        <li>Leave that window open, come back here and choose Look again.</li>
      </ol>
      <p className="muted">Ollama and LM Studio are found the same way.</p>
    </div>
  );
}

function OtherAddress({ current, onConnected }: Omit<Props, "onCancel">) {
  const [address, setAddress] = useState("");
  const [apiKey, setApiKey] = useState("");
  const [server, setServer] = useState<FoundServer | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  async function submit(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError("");
    setServer(null);
    try {
      setServer(await api<FoundServer>("POST", "/api/look", { address, apiKey }));
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(false);
    }
  }

  return (
    <section>
      <h2>Another address</h2>
      <form onSubmit={(e) => void submit(e)} className="address">
        <label>
          Address
          <input value={address} onChange={(e) => { setAddress(e.target.value); setServer(null); }} placeholder="http://127.0.0.1:8000" spellCheck={false} autoComplete="off" required />
        </label>
        <label>
          API key, if it needs one
          <input type="password" value={apiKey} onChange={(e) => { setApiKey(e.target.value); setServer(null); }} autoComplete="off" />
        </label>
        <button disabled={busy}>{busy ? "Looking…" : "List its models"}</button>
      </form>
      {error && <p className="notice bad" role="alert">{error}</p>}
      {server && <Server server={server} apiKey={apiKey} current={current} onConnected={onConnected} />}
    </section>
  );
}
