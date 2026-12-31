/** What the browser and the server exchange. */
import type { GuideQuestion } from "./guide.ts";
import type { Api } from "./providers.ts";
import type { SpecStatus } from "./spec.ts";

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

/** What a model is used for: thinking is the specs, their split into tasks and Verify; coding is building the tasks. */
export type Role = "thinking" | "coding";

/** A place for a model. A backup takes over when the model of that role fails. */
export const SLOTS = ["thinking", "coding", "thinkingBackup", "codingBackup"] as const;
export type Slot = (typeof SLOTS)[number];

export const roleOf = (slot: Slot): Role => (slot === "coding" || slot === "codingBackup" ? "coding" : "thinking");
export const backupOf = (role: Role): Slot => (role === "coding" ? "codingBackup" : "thinkingBackup");
export const sameModel = (a: { baseUrl: string; model: string }, b: { baseUrl: string; model: string }): boolean => a.baseUrl === b.baseUrl && a.model === b.model;

/** The thinking model is always there once one is connected. It does everything when there is no coding model. */
export type Models = Record<Slot, Connection | null>;

export interface AppState {
  version: string;
  project: { name: string; path: string };
  models: Models;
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

export interface SpecSummary {
  id: string;
  title: string;
  status: SpecStatus;
  requirements: number;
  questions: number;
  tasks: number;
  /** How many of them are done. */
  done: number;
  /** The spec changed after its tasks were saved. */
  stale: boolean;
  /** The file has another status than this one, because it changed outside the app or was made by an earlier version. */
  behind: boolean;
  /** The requirements that have a number, to match with their verdicts. */
  numbered: { number: number; text: string }[];
  /** Why the file cannot be read as a spec. */
  problem?: string;
}

export interface SpecFile {
  id: string;
  status: SpecStatus;
  /** The Markdown without the header. */
  body: string;
  /** Changes when the file does. Send it back to save. */
  version: string;
}

/** What POST /api/specs/draft takes: a description for a new spec, or a spec to change. */
export interface DraftRequest {
  description?: string;
  body?: string;
  answers?: { question: string; answer: string }[];
  change?: string;
  /** The spec being changed, when it is saved. */
  id?: string;
}

export interface TasksFile {
  spec: SpecFile;
  /** The Markdown without the header, or null when the spec has not been split yet. */
  body: string | null;
  /** Changes when the file does. null when there is no file. */
  version: string | null;
  /** The spec changed after these tasks were saved. */
  stale: boolean;
}

/** What the page that verifies a spec starts from. */
export interface VerifyState extends TasksFile {
  /** Changes when the project's files do. */
  code: string;
}

/** One file of a proposal. Texts have plain line breaks. */
export interface FileChange {
  path: string;
  /** What is on disk. null for a new file. */
  before: string | null;
  /** What it becomes. null to delete it. */
  after: string | null;
}

/** A line the model quoted, found in the project. */
export interface Quote {
  path: string;
  line: number;
  text: string;
  /** It is in a test. */
  test: boolean;
}

/** What the model found about one requirement. */
export interface Verdict {
  number: number;
  /** The text that was judged. */
  requirement: string;
  /** Changes when the project's files do. */
  code: string;
  result: "met" | "not met" | "unclear";
  why: string;
  missing: string[];
  quotes: Quote[];
  /** The person said so, not the model. */
  byPerson?: boolean;
  /** A task that covers the requirement changed the code since. */
  outdated?: boolean;
}

export interface Commit {
  hash: string;
  message: string;
}

export interface ChangedFile {
  path: string;
  kind: "added" | "changed" | "deleted";
  /** Whether before and after are given. Not for files that are not text, are very large, or hold secrets. */
  shown: boolean;
  before: string | null;
  after: string | null;
  /** A new file that usually holds secrets. It is never committed here. */
  secret: boolean;
}

/** What changed in a project since its last commit that is not temporary. */
export type ProjectChanges =
  | { repository: false }
  | {
      repository: true;
      /** null when no branch is checked out. */
      branch: string | null;
      /** What git is in the middle of, such as "a merge". */
      busy?: string;
      last: Commit | null;
      /** The commits that the checks made since, the newest first. */
      tries: Commit[];
      files: ChangedFile[];
      /** Changes when any of this does. Send it back to commit. */
      version: string;
    };

/** One line of the newline-delimited JSON that the model's answers are sent as. */
export type TryEvent =
  | { type: "text"; text: string }
  | { type: "thinking"; text: string }
  /** The finished spec or list of tasks, cleaned up. It comes just before "done". */
  | { type: "document"; body: string }
  /** The questions that help to describe a feature. */
  | { type: "questions"; questions: GuideQuestion[] }
  /** The project files the model was given. */
  | { type: "read"; files: string[] }
  /** The answer could not be used, and the model is asked again. */
  | { type: "retry"; reason: string }
  | { type: "changes"; changes: FileChange[] }
  /** The first model failed, and its backup starts again. */
  | { type: "backup"; from: string; to: string; reason: string }
  /** What the person has to do, because no change of the files can fix the failure. */
  | { type: "advice"; text: string }
  /** The model starts on this requirement. */
  | { type: "verifying"; number: number }
  | { type: "verdict"; verdict: Verdict }
  | { type: "done"; stats: AnswerStats }
  | { type: "error"; message: string };

/** One line of what a run of the checks is sent as. */
export type CheckEvent =
  | { type: "command"; command: string }
  | { type: "output"; text: string }
  /** code is that of the last command, or null when something ended it. */
  | { type: "done"; ok: boolean; code: number | null; seconds: number }
  | { type: "error"; message: string };
