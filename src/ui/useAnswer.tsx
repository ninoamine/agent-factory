import { useEffect, useRef, useState } from "react";
import type { GuideQuestion } from "../shared/guide.ts";
import type { AnswerStats, FileChange, TryEvent, Verdict } from "../shared/types.ts";

export interface Answer {
  phase: "waiting" | "thinking" | "writing" | "done" | "stopped" | "failed";
  text: string;
  thinking: string;
  stats?: AnswerStats;
  error?: string;
  /** Project files the model was given. */
  files?: string[];
  /** Why the model was asked a second time. */
  retry?: string;
  /** The backup took over. */
  backup?: { from: string; to: string; reason: string };
}

interface Results {
  document?(body: string): void;
  questions?(questions: GuideQuestion[]): void;
  changes?(changes: FileChange[]): void;
  advice?(text: string): void;
  verifying?(number: number): void;
  verdict?(verdict: Verdict): void;
}

type Ask = (signal: AbortSignal, onEvent: (e: TryEvent) => void) => Promise<void>;

/** Follows one answer of the model. Leaving the page stops it. */
export function useAnswer() {
  const [answer, setAnswer] = useState<Answer | null>(null);
  const controller = useRef<AbortController | null>(null);
  useEffect(() => () => controller.current?.abort(), []);

  const running = answer !== null && ["waiting", "thinking", "writing"].includes(answer.phase);

  async function start(ask: Ask, on: Results = {}) {
    if (running) return;
    const mine = new AbortController();
    controller.current = mine;
    setAnswer({ phase: "waiting", text: "", thinking: "" });
    const update = (change: (a: Answer) => Answer) => {
      if (!mine.signal.aborted) setAnswer((a) => a && change(a));
    };
    try {
      await ask(mine.signal, (event) => {
        if (event.type === "text") update((a) => ({ ...a, phase: "writing", text: a.text + event.text }));
        else if (event.type === "thinking") update((a) => ({ ...a, phase: "thinking", thinking: a.thinking + event.text }));
        else if (event.type === "done") update((a) => ({ ...a, phase: "done", stats: event.stats }));
        else if (event.type === "error") update((a) => ({ ...a, phase: "failed", error: event.message }));
        else if (event.type === "read") update((a) => ({ ...a, phase: "waiting", text: "", files: event.files }));
        else if (event.type === "retry") update((a) => ({ ...a, retry: event.reason }));
        else if (event.type === "backup") {
          const { from, to, reason } = event;
          update(() => ({ phase: "waiting", text: "", thinking: "", backup: { from, to, reason } }));
        }
        else if (mine.signal.aborted) return;
        else if (event.type === "document") on.document?.(event.body);
        else if (event.type === "questions") on.questions?.(event.questions);
        else if (event.type === "advice") on.advice?.(event.text);
        else if (event.type === "verifying") on.verifying?.(event.number);
        else if (event.type === "verdict") on.verdict?.(event.verdict);
        else on.changes?.(event.changes);
      });
    } catch (err) {
      update((a) => ({ ...a, phase: "failed", error: (err as Error).message }));
    }
  }

  function stop() {
    controller.current?.abort();
    setAnswer((a) => a && { ...a, phase: "stopped" });
  }

  return { answer, running, start, stop };
}

/** The model's text as it comes, and as it was when it could not be used. */
export function Writing({ answer, running, open }: { answer: Answer; running: boolean; open?: boolean }) {
  if (answer.phase === "done") return null;
  const text = answer.text.trim();
  return (
    <div className="answer" aria-busy={running}>
      {answer.error && <p className="notice bad" role="alert">{answer.error}</p>}
      <TookOver answer={answer} />
      {answer.phase === "stopped" && <p className="muted">Stopped. Nothing was changed.</p>}
      <Reasoning text={answer.thinking} />
      {text && (open ? <p className="text">{text}</p> : <details open={answer.phase === "failed"}><summary>What the model wrote</summary><p>{text}</p></details>)}
    </div>
  );
}

/** Says that the backup did the work. Pages show it at the top once the answer is there. When it failed too, the error says so. */
export function TookOver({ answer }: { answer: Answer }) {
  if (!answer.backup || answer.phase === "failed") return null;
  const { from, to, reason } = answer.backup;
  return <p className="muted took-over" role="status"><span className="model">{from}</span> failed, so its backup <span className="model">{to}</span> took over. {reason}</p>;
}

export function Progress({ phase }: { phase: Answer["phase"] }) {
  return <Elapsed word={phase === "waiting" ? "Reading your message" : phase === "thinking" ? "Reasoning" : "Writing"} />;
}

export const duration = (seconds: number): string => `${seconds >= 60 ? `${Math.floor(seconds / 60)} min ` : ""}${Math.floor(seconds) % 60} s`;

/** What is going on, and for how long. */
export function Elapsed({ word }: { word: string }) {
  const [seconds, setSeconds] = useState(0);
  useEffect(() => {
    const started = Date.now();
    const timer = setInterval(() => setSeconds(Math.floor((Date.now() - started) / 1000)), 500);
    return () => clearInterval(timer);
  }, []);
  return (
    <span className="muted progress">
      <span role="status">{word}</span> <span>{duration(seconds)}</span>
    </span>
  );
}

export function Reasoning({ text }: { text: string }) {
  if (!text.trim()) return null;
  return (
    <details>
      <summary>Reasoning</summary>
      <p>{text.trim()}</p>
    </details>
  );
}
