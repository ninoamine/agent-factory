import { type Api, PROVIDERS } from "../shared/providers.ts";
import type { AnswerStats, FoundServer, ModelInfo } from "../shared/types.ts";
import * as anthropic from "./anthropic.ts";
import { explain, IdleError, ModelError } from "./errors.ts";
import * as openai from "./openai.ts";
import type { StoredConnection } from "./settings.ts";

/** What the rest of the app uses. Which protocol a server speaks matters only in here. */
const ADAPTERS = { openai, anthropic };

/** Where local model servers listen unless told otherwise. */
export const KNOWN_SERVERS = [
  { name: "colibri", baseUrl: "http://127.0.0.1:8000/v1" },
  { name: "Ollama", baseUrl: "http://127.0.0.1:11434/v1" },
  { name: "LM Studio", baseUrl: "http://127.0.0.1:1234/v1" },
];

const LIST_TIMEOUT = 5_000;
/** Reading a long prompt on a laptop CPU can take many minutes (R10). */
export const IDLE_TIMEOUT = 15 * 60_000;
/** A typed name without a dot, an IP address or .local is a computer nearby. The rest gets https, so a key never travels in the clear. */
function onThisNetwork(address: string): boolean {
  const host = address.replace(/[:/].*$/, "");
  return !host.includes(".") || /^[\d.]+$/.test(host) || host.endsWith(".local");
}

/** Accepts what people type: no scheme, a trailing slash, no /v1. */
export function normalizeBaseUrl(input: string, api: Api = "openai"): string {
  let text = input.trim();
  if (!text) throw new ModelError("Type the address of the model server, for example http://127.0.0.1:8000.");
  if (!/^[a-z][a-z0-9+.-]*:\/\//i.test(text)) text = `${onThisNetwork(text) ? "http" : "https"}://${text}`;
  let url: URL;
  try {
    url = new URL(text);
  } catch {
    throw new ModelError(`"${input.trim()}" is not a valid address. Example: http://127.0.0.1:8000.`);
  }
  if (url.protocol !== "http:" && url.protocol !== "https:") throw new ModelError("The address must start with http:// or https://.");
  if (url.username || url.password) throw new ModelError("Put the API key in its own field, not in the address.");
  const path = url.pathname.replace(/\/+$/, "").replace(/\/(chat\/completions|models)$/, "");
  const bare = url.origin + path;
  if (api === "anthropic") return bare.replace(/\/v1(\/messages)?$/, ""); // its client adds /v1 itself
  return path === "" && !PROVIDERS.some((p) => p.baseUrl === bare) ? `${bare}/v1` : bare;
}

export interface Server {
  api: Api;
  baseUrl: string;
  apiKey?: string;
}

export interface ModelList {
  models: ModelInfo[];
  /** The server software, when the answer tells it. */
  software?: string;
}

/** Asks a server which models it offers. It never runs a model (R12). */
export async function listModels(server: Server, timeout = LIST_TIMEOUT): Promise<ModelList> {
  // The signal bounds the whole exchange; the idle timer alone would let a slow trickle run on.
  const signal = AbortSignal.timeout(timeout * 2);
  try {
    return await ADAPTERS[server.api].listModels(server, timeout, signal);
  } catch (err) {
    if (signal.aborted) throw explain(new IdleError(timeout * 2), server.baseUrl);
    throw explain(err, server.baseUrl);
  }
}

/** Looks for model servers at the given addresses, all at once (R3). */
export async function findServers(known = KNOWN_SERVERS): Promise<FoundServer[]> {
  const found = await Promise.all(
    known.map(async ({ name, baseUrl }): Promise<FoundServer | null> => {
      try {
        const { models, software } = await listModels({ api: "openai", baseUrl }, 1500);
        return { name: software ?? name, api: "openai", baseUrl, models };
      } catch {
        return null;
      }
    }),
  );
  return found.filter((s) => s !== null);
}

export interface ChatHandlers {
  onText(text: string): void;
  onThinking(text: string): void;
  signal: AbortSignal;
}

/** Sends one message and streams the answer (R7 to R11). */
export async function chat(c: StoredConnection, prompt: string, h: ChatHandlers, idleTimeout = IDLE_TIMEOUT): Promise<AnswerStats> {
  try {
    return await ADAPTERS[c.api].chat(c, prompt, h, idleTimeout);
  } catch (err) {
    h.signal.throwIfAborted();
    throw explain(err, c.baseUrl);
  }
}
