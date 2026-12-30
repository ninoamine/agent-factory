import { useState, type FormEvent, type KeyboardEvent } from "react";
import type { AnswerStats, Role } from "../shared/types.ts";
import { ask } from "./api.ts";
import { Progress, Reasoning, useAnswer } from "./useAnswer.tsx";

const EXAMPLE = "Write three testable requirements for a to-do list app. One line each.";

interface Props {
  /** The names of both models, when there are two to choose from. */
  models: Record<Role, string> | null;
  first: Role;
}

export function TryModel({ models, first }: Props) {
  const [role, setRole] = useState(first);
  const [prompt, setPrompt] = useState(EXAMPLE);
  const { answer, running, start, stop } = useAnswer();

  function send(e?: FormEvent) {
    e?.preventDefault();
    if (prompt.trim()) void start((signal, onEvent) => ask("/api/try", { prompt, role }, signal, onEvent));
  }

  function keys(e: KeyboardEvent) {
    if (e.key === "Enter" && (e.ctrlKey || e.metaKey)) send();
  }

  return (
    <section className="try">
      <h1>Try the model</h1>
      <p className="lead">Send a message to see how well it answers, and how fast. Nothing in your project is read or changed.</p>
      <form onSubmit={send}>
        {models && (
          <label className="which">
            Model
            <select value={role} disabled={running} onChange={(e) => setRole(e.target.value as Role)}>
              <option value="thinking">Thinking: {models.thinking}</option>
              <option value="coding">Coding: {models.coding}</option>
            </select>
          </label>
        )}
        <label htmlFor="prompt">Message</label>
        <textarea id="prompt" rows={3} value={prompt} onChange={(e) => setPrompt(e.target.value)} onKeyDown={keys} />
        <div className="actions">
          {/* The keys keep these two apart: reusing one element would turn the click on Stop into a submit. */}
          {running ? <button key="stop" type="button" onClick={stop}>Stop</button> : <button key="send" className="primary" disabled={!prompt.trim()}>Send</button>}
          {running && answer && <Progress phase={answer.phase} />}
        </div>
      </form>
      {answer && (
        <div className="answer" aria-busy={running}>
          <Reasoning text={answer.thinking} />
          {answer.text.trim() && <p className="text">{answer.text.trim()}</p>}
          {answer.phase === "stopped" && <p className="muted">Stopped.</p>}
          {answer.phase === "done" && !answer.text.trim() && <p>The model finished without writing an answer. Try again, or word the message differently.</p>}
          {answer.error && <p className="notice bad" role="alert">{answer.error}</p>}
          {answer.stats && <Stats stats={answer.stats} />}
        </div>
      )}
    </section>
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
