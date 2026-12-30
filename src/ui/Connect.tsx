import { useCallback, useEffect, useState, type FormEvent } from "react";
import { type Api, PROVIDERS, providerAt } from "../shared/providers.ts";
import type { Connection, FoundServer, Role } from "../shared/types.ts";
import { api } from "./api.ts";

interface Props {
  role: Role;
  /** The model this one replaces. */
  current: Connection | null;
  /** The other model. A key saved for its server works here too. */
  other: Connection | null;
  onConnected(c: Connection): void;
  onCancel: (() => void) | undefined;
}

export function Connect({ onCancel, ...shared }: Props) {
  const { role, current } = shared;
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
        <h1>{role === "coding" ? (current ? "Change the coding model" : "Choose a coding model") : current ? "Change the thinking model" : "Connect a model"}</h1>
        {onCancel && <button onClick={onCancel}>Cancel</button>}
      </div>
      <p className="lead">
        {role === "coding" ? "It builds and corrects the tasks, so it gets the spec, the tasks and your project's files. " : ""}
        Use any model: a hosted one with your API key, or one running on this computer.
      </p>

      <Hosted {...shared} />

      <section>
        <div className="title">
          <h2>On this computer</h2>
          <button onClick={() => void search()} disabled={searching}>{searching ? "Looking…" : "Look again"}</button>
        </div>
        {error && <p className="notice bad" role="alert">{error}</p>}
        {servers?.map((s) => <Server key={s.baseUrl} server={s} {...shared} />)}
        {servers?.length === 0 && <NoServer />}
      </section>

      <OtherAddress {...shared} />
    </>
  );
}

type Shared = Omit<Props, "onCancel">;

function Server({ server, apiKey, role, current, onConnected }: Shared & { server: FoundServer; apiKey?: string }) {
  const [busy, setBusy] = useState("");
  const [error, setError] = useState("");
  const [filter, setFilter] = useState("");
  const shown = server.models.filter((m) => m.id.toLowerCase().includes(filter.trim().toLowerCase()));

  async function use(model: string) {
    setBusy(model);
    setError("");
    try {
      onConnected(await api<Connection>("PUT", role === "coding" ? "/api/coding" : "/api/connection", { api: server.api, baseUrl: server.baseUrl, model, apiKey }));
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
      {server.models.length === 0 && <p>This server answers but offers no model. Load one there, then look again.</p>}
      {server.models.length > 8 && (
        <label className="filter">
          Find one of its {server.models.length} models
          <input type="search" value={filter} onChange={(e) => setFilter(e.target.value)} spellCheck={false} autoComplete="off" />
        </label>
      )}
      {server.models.length > 0 && shown.length === 0 && <p>No model has “{filter.trim()}” in its name.</p>}
      <ul>
        {shown.map((m) => {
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

function NoServer() {
  return (
    <div className="empty">
      <p>No model server is running on this computer. To run a model here for free, start one of these, then choose Look again:</p>
      <ul>
        <li><a href="https://ollama.com/download" target="_blank" rel="noreferrer">Ollama</a></li>
        <li><a href="https://lmstudio.ai" target="_blank" rel="noreferrer">LM Studio</a>, with its local server turned on</li>
        <li><a href="https://github.com/JustVugg/colibri#the-one-step-way" target="_blank" rel="noreferrer">colibri</a>, handy for testing open-source models on a small computer</li>
      </ul>
    </div>
  );
}

/** Asks a server for its models and keeps what came back. */
function useLook(role: Role) {
  const [server, setServer] = useState<FoundServer | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const clear = () => {
    setServer(null);
    setError("");
  };
  async function look(request: { api: Api; address: string; apiKey: string }) {
    setBusy(true);
    clear();
    try {
      setServer(await api<FoundServer>("POST", "/api/look", { ...request, role }));
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(false);
    }
  }
  return { server, busy, error, clear, look };
}

function Hosted(shared: Shared) {
  const { role, current, other } = shared;
  const [provider, setProvider] = useState(providerAt(current?.baseUrl) ?? PROVIDERS[0]!);
  const [apiKey, setApiKey] = useState("");
  const { server, busy, error, clear, look } = useLook(role);
  const saved = [current, other].some((c) => c?.hasKey && c.baseUrl === provider.baseUrl);

  function submit(e: FormEvent) {
    e.preventDefault();
    void look({ api: provider.api, address: provider.baseUrl, apiKey });
  }

  return (
    <section>
      <h2>Hosted, with an API key</h2>
      <form onSubmit={submit} className="address hosted">
        <label>
          Provider
          <select value={provider.name} disabled={busy} onChange={(e) => { setProvider(PROVIDERS.find((p) => p.name === e.target.value)!); setApiKey(""); clear(); }}>
            {PROVIDERS.map((p) => <option key={p.name}>{p.name}</option>)}
          </select>
        </label>
        <label>
          API key
          <input type="password" value={apiKey} disabled={busy} onChange={(e) => { setApiKey(e.target.value); clear(); }} placeholder={saved ? "Saved. Leave empty to keep it" : ""} autoComplete="off" required={!saved} />
        </label>
        <button disabled={busy}>{busy ? "Looking…" : "List its models"}</button>
      </form>
      <p className="muted note">
        <a href={provider.keyUrl} target="_blank" rel="noreferrer">Get a key from {provider.name}</a>. Your messages go to {provider.name}, which may charge for them.
      </p>
      {error && <p className="notice bad" role="alert">{error}</p>}
      {server && <Server server={server} apiKey={apiKey} {...shared} />}
    </section>
  );
}

function OtherAddress(shared: Shared) {
  const [address, setAddress] = useState("");
  const [protocol, setProtocol] = useState<Api>("openai");
  const [apiKey, setApiKey] = useState("");
  const { server, busy, error, clear, look } = useLook(shared.role);

  function submit(e: FormEvent) {
    e.preventDefault();
    void look({ api: protocol, address, apiKey });
  }

  return (
    <section>
      <h2>Another address</h2>
      <form onSubmit={submit} className="address">
        <label>
          Address
          <input value={address} disabled={busy} onChange={(e) => { setAddress(e.target.value); clear(); }} placeholder="https://models.example.com/v1" spellCheck={false} autoComplete="off" required />
        </label>
        <label>
          Compatible with
          <select value={protocol} disabled={busy} onChange={(e) => { setProtocol(e.target.value as Api); clear(); }}>
            <option value="openai">OpenAI</option>
            <option value="anthropic">Anthropic</option>
          </select>
        </label>
        <label>
          API key, if it needs one
          <input type="password" value={apiKey} disabled={busy} onChange={(e) => { setApiKey(e.target.value); clear(); }} autoComplete="off" />
        </label>
        <button disabled={busy}>{busy ? "Looking…" : "List its models"}</button>
      </form>
      {error && <p className="notice bad" role="alert">{error}</p>}
      {server && <Server server={server} apiKey={apiKey} {...shared} />}
    </section>
  );
}
