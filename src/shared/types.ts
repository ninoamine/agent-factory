/** What the browser and the server exchange. */
import type { Api } from "./providers.ts";

export interface ModelInfo {
  id: string;
  /** Tokens of context, when the server reports it. */
  contextLength?: number;
}

export interface FoundServer {
  name: string;
  api: Api;
  baseUrl: string;
  models: ModelInfo[];
}

export interface Connection {
  api: Api;
  baseUrl: string;
  model: string;
  contextLength?: number;
  hasKey: boolean;
}

export interface AppState {
  version: string;
  project: { name: string; path: string };
  connection: Connection | null;
}

export interface ConnectionStatus {
  ok: boolean;
  message?: string;
}

export interface AnswerStats {
  seconds: number;
  /** Seconds until the first piece of text or reasoning. */
  firstTokenSeconds?: number;
  promptTokens?: number;
  answerTokens?: number;
  /** The part of answerTokens spent on reasoning that the provider does not show. */
  hiddenTokens?: number;
}

/** One line of the newline-delimited JSON that POST /api/try answers with. */
export type TryEvent =
  | { type: "text"; text: string }
  | { type: "thinking"; text: string }
  | { type: "done"; stats: AnswerStats }
  | { type: "error"; message: string };
