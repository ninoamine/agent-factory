import { useEffect, useRef, useState, type FormEvent, type KeyboardEvent } from "react";
import type { AnswerStats } from "../shared/types.ts";
import { tryModel } from "./api.ts";

const EXAMPLE = "Write three testable requirements for a to-do list app. One line each.";

interface Answer {
  phase: "waiting" | "thinking" | "writing" | "done" | "stopped" | "failed";
  text: string;
  thinking: string;
  stats?: AnswerStats;
  error?: string;
}

export function TryModel() {
  const [prompt, setPrompt] = useState(EXAMPLE);
  const [answer, setAnswer] = useState<Answer | null>(null);
  const stop = useRef<AbortController | null>(null);
  useEffect(() => () => stop.current?.abort(), []);

  const running = answer !== null && ["waiting", "thinking", "writing"].includes(answer.phase);

  async function send(e?: FormEvent) {
    e?.preventDefault();
    if (running || !prompt.trim()) return;
    const controller = new AbortController();
    stop.current = controller;
    setAnswer({ phase: "waiting", text: "", thinking: "" });
    const update = (change: (a: Answer) => Answer) => {
      if (!controller.signal.aborted) setAnswer((a) => a && change(a));
    };
    try {
      await tryModel(prompt, controller.signal, (event) => {
        if (event.type === "text") update((a) => ({ ...a, phase: "writing", text: a.text + event.text }));
        else if (event.type === "thinking") update((a) => ({ ...a, phase: "thinking", thinking: a.thinking + event.text }));
        else if (event.type === "done") update((a) => ({ ...a, phase: "done", stats: event.stats }));
        else update((a) => ({ ...a, phase: "failed", error: event.message }));
      });
    } catch (err) {
      update((a) => ({ ...a, phase: "failed", error: (err as Error).message }));
    }
  }

  function halt() {
    stop.current?.abort();
    setAnswer((a) => a && { ...a, phase: "stopped" });
  }

  function keys(e: KeyboardEvent) {
    if (e.key === "Enter" && (e.ctrlKey || e.metaKey)) void send();
  }

  return (
    <section className="try">
      <h1>Try the model</h1>
      <p className="lead">Send a message to see how well it answers, and how fast. Nothing in your project is read or changed.</p>
      <form onSubmit={(e) => void send(e)}>
        <label htmlFor="prompt">Message</label>
        <textarea id="prompt" rows={3} value={prompt} onChange={(e) => setPrompt(e.target.value)} onKeyDown={keys} />
        <div className="actions">
          {/* The keys keep these two apart: reusing one element would turn the click on Stop into a submit. */}
          {running ? <button key="stop" type="button" onClick={halt}>Stop</button> : <button key="send" className="primary" disabled={!prompt.trim()}>Send</button>}
          {running && <Progress phase={answer.phase} />}
        </div>
      </form>
      {answer && (
        <div className="answer" aria-busy={running}>
          {answer.thinking && (
            <details>
              <summary>Reasoning</summary>
              <p>{answer.thinking}</p>
            </details>
          )}
          {answer.text && <p className="text">{answer.text}</p>}
          {answer.phase === "stopped" && <p className="muted">Stopped.</p>}
          {answer.phase === "done" && !answer.text && <p>The model finished without writing an answer. Try again, or word the message differently.</p>}
          {answer.error && <p className="notice bad" role="alert">{answer.error}</p>}
          {answer.stats && <Stats stats={answer.stats} />}
        </div>
      )}
    </section>
  );
}

function Progress({ phase }: { phase: Answer["phase"] }) {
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

function Stats({ stats }: { stats: AnswerStats }) {
  const { seconds, firstTokenSeconds, promptTokens, answerTokens, hiddenTokens = 0 } = stats;
  const written = (answerTokens ?? 0) - hiddenTokens;
  // Reasoning a provider hides comes before the first word, so it is left out of the speed.
  // The first token is out when the clock for writing starts, so it is not counted in the speed.
  const writing = seconds - (firstTokenSeconds ?? 0);
  const speed = written > 1 && writing > 0.05 ? (written - 1) / writing : undefined;
  const parts = [
    `${seconds.toFixed(1)} s in total`,
    firstTokenSeconds !== undefined && `${firstTokenSeconds.toFixed(1)} s before the first word`,
    speed !== undefined && `${speed.toFixed(1)} tokens per second`,
    promptTokens !== undefined && answerTokens !== undefined && `${promptTokens.toLocaleString("en")} tokens read, ${answerTokens.toLocaleString("en")} written`,
  ].filter(Boolean);
  return (
    <ul className="stats">
      {parts.map((p) => <li key={p as string}>{p}</li>)}
    </ul>
  );
}
