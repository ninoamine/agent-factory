import { useCallback, useEffect, useState, type FormEvent } from "react";
import { type Api, PROVIDERS, providerAt } from "../shared/providers.ts";
import { type Connection, type FoundServer, type Models, sameModel, type Slot } from "../shared/types.ts";
import { api } from "./api.ts";

interface Props {
  /** What the model is for. */
  slot: Slot;
  models: Models;
  onConnected(c: Connection): void;
  onCancel: (() => void) | undefined;
}

export function Connect({ onCancel, ...shared }: Props) {
  const { slot, models } = shared;
  const change = models[slot] !== null;
  const titles: Record<Slot, string> = {
    thinking: change ? "Change the thinking model" : "Connect a model",
    coding: change ? "Change the coding model" : "Choose a coding model",
    thinkingBackup: `${change ? "Change the" : "Choose a"} backup for ${models.thinking?.model}`,
    codingBackup: `${change ? "Change the" : "Choose a"} backup for ${models.coding?.model}`,
  };
  const about: Record<Slot, string> = {
    thinking: "",
    coding: "It builds and corrects the tasks, so it gets the spec, the tasks and your project's files.",
    thinkingBackup: "It takes over when that model fails, so it gets the same specs and project files.",
    codingBackup: "It takes over when that model fails, so it gets the same specs and project files.",
  };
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
        <h1>{titles[slot]}</h1>
        {onCancel && <button onClick={onCancel}>Cancel</button>}
      </div>
      <p className="lead">
        {about[slot]} Use any model: a hosted one with your API key, or one running on this computer.
      </p>

      <Known {...shared} />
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

function Server({ server, apiKey, slot, models, onConnected }: Shared & { server: FoundServer; apiKey?: string }) {
  const [busy, setBusy] = useState("");
  const [error, setError] = useState("");
  const [filter, setFilter] = useState("");
  const shown = server.models.filter((m) => m.id.toLowerCase().includes(filter.trim().toLowerCase()));

  async function use(model: string) {
    setBusy(model);
    setError("");
    try {
      onConnected(await api<Connection>("PUT", `/api/models/${slot}`, { api: server.api, baseUrl: server.baseUrl, model, apiKey }));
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
          const current = models[slot];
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

/** The models that are connected for something else, to pick without entering anything again. */
function Known({ slot, models, onConnected }: Shared) {
  const primary = slot === "thinkingBackup" ? models.thinking : slot === "codingBackup" ? models.coding : null;
  const not = [models[slot], primary];
  const known: Connection[] = [];
  for (const m of Object.values(models)) if (m && ![...not, ...known].some((k) => k && sameModel(k, m))) known.push(m);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  if (known.length === 0) return null;

  async function use({ api: protocol, baseUrl, model }: Connection) {
    setBusy(true);
    setError("");
    try {
      onConnected(await api<Connection>("PUT", `/api/models/${slot}`, { api: protocol, baseUrl, model }));
    } catch (e) {
      setError((e as Error).message);
      setBusy(false);
    }
  }

  return (
    <section>
      <h2>Already connected</h2>
      <div className="server">
        <ul>
          {known.map((m) => (
            <li key={`${m.baseUrl} ${m.model}`}>
              <span className="model">{m.model}</span>
              <span className="muted">{providerAt(m.baseUrl)?.name ?? m.baseUrl}</span>
              <button className="primary" disabled={busy} onClick={() => void use(m)} aria-label={`Use ${m.model}`}>Use</button>
            </li>
          ))}
        </ul>
        {error && <p className="notice bad" role="alert">{error}</p>}
      </div>
    </section>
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
function useLook(slot: Slot) {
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
      setServer(await api<FoundServer>("POST", "/api/look", { ...request, slot }));
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(false);
    }
  }
  return { server, busy, error, clear, look };
}

function Hosted(shared: Shared) {
  const { slot, models } = shared;
  const [provider, setProvider] = useState(providerAt(models[slot]?.baseUrl) ?? PROVIDERS[0]!);
  const [apiKey, setApiKey] = useState("");
  const { server, busy, error, clear, look } = useLook(slot);
  const saved = Object.values(models).some((c) => c?.hasKey && c.baseUrl === provider.baseUrl);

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
  const { server, busy, error, clear, look } = useLook(shared.slot);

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
