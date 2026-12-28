import { useEffect, useRef, useState } from "react";
import type { AnswerStats, TryEvent } from "../shared/types.ts";

export interface Answer {
  phase: "waiting" | "thinking" | "writing" | "done" | "stopped" | "failed";
  text: string;
  thinking: string;
  stats?: AnswerStats;
  error?: string;
}

type Ask = (signal: AbortSignal, onEvent: (e: TryEvent) => void) => Promise<void>;

/** Follows one answer of the model. Leaving the page stops it. */
export function useAnswer() {
  const [answer, setAnswer] = useState<Answer | null>(null);
  const controller = useRef<AbortController | null>(null);
  useEffect(() => () => controller.current?.abort(), []);

  const running = answer !== null && ["waiting", "thinking", "writing"].includes(answer.phase);

  async function start(ask: Ask, onSpec?: (body: string) => void) {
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
        else if (!mine.signal.aborted) onSpec?.(event.body);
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

export function Progress({ phase }: { phase: Answer["phase"] }) {
  const [seconds, setSeconds] = useState(0);
  useEffect(() => {
    const started = Date.now();
    const timer = setInterval(() => setSeconds(Math.floor((Date.now() - started) / 1000)), 500);
    return () => clearInterval(timer);
  }, []);
  const word = phase === "waiting" ? "Reading your message" : phase === "thinking" ? "Reasoning" : "Writing";
  return (
    <span className="muted progress">
      <span role="status">{word}</span> <span>{seconds} s</span>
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
