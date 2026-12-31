import { type FormEvent, type ReactNode, useEffect, useLayoutEffect, useRef, useState } from "react";
import { capped, clean, excerpt, notInstalled } from "../shared/output.ts";
import type { CheckEvent } from "../shared/types.ts";
import { api, ask } from "./api.ts";
import { useRunning } from "./pages.tsx";
import { duration, Elapsed } from "./useAnswer.tsx";

export interface CheckResult {
  ok: boolean;
  /** One line on how it ended. */
  summary: string;
  output: string;
  /** The program that is not on this computer. No change of the code brings it. */
  notFound?: string;
  /** What the model gets of a failure (R7 of run-checks). */
  failure?: string;
}

const MAX_OUTPUT = 200_000;
/** Small enough for a model with little context, next to the project's files. */
const MAX_FAILURE = 8_000;

/** Runs the project's own commands and shows what they print. They go on while you are on another page of the app. */
export function Checks({ result, onResult, onRunning, disabled, children }: {
  result: CheckResult | null;
  onResult: (r: CheckResult | null) => void;
  onRunning: (running: boolean) => void;
  disabled: boolean;
  /** Where to go once the checks pass. */
  children?: ReactNode;
}) {
  const [commands, setCommands] = useState<string | null>(null);
  const [live, setLive] = useState<string | null>(null);
  const [error, setError] = useState("");
  const controller = useRef<AbortController | null>(null);
  const running = live !== null;
  useRunning(running);

  useEffect(() => {
    api<{ commands: string }>("GET", "/api/checks").then((s) => setCommands(s.commands), (e: Error) => setError(e.message));
    return () => controller.current?.abort();
  }, []);

  async function run(e: FormEvent) {
    e.preventDefault();
    const mine = new AbortController();
    controller.current = mine;
    setError("");
    onResult(null);
    onRunning(true);
    setLive("");
    let raw = "";
    let printed = ""; // by the last command
    let command = "";
    let end: Extract<CheckEvent, { type: "done" | "error" }> | undefined;
    const timer = setInterval(() => setLive(clean(raw)), 200);
    try {
      await ask<CheckEvent>("/api/checks/run", { commands }, mine.signal, (event) => {
        if (event.type === "command") {
          command = event.command;
          printed = "";
          raw += `${raw && !raw.endsWith("\n") ? "\n" : ""}$ ${command}\n`;
        } else if (event.type === "output") {
          raw += event.text;
          printed += event.text;
          if (raw.length > MAX_OUTPUT * 2) raw = capped(raw, MAX_OUTPUT);
          if (printed.length > MAX_OUTPUT * 2) printed = capped(printed, MAX_OUTPUT);
        } else end = event;
      });
    } catch (err) {
      if (!mine.signal.aborted) end = { type: "error", message: (err as Error).message };
    }
    clearInterval(timer);
    const output = capped(clean(raw), MAX_OUTPUT);
    if (mine.signal.aborted) onResult({ ok: false, summary: "Stopped.", output });
    else if (end?.type === "error") setError(end.message);
    else if (end?.ok) onResult({ ok: true, summary: `Checks passed in ${duration(end.seconds)}.`, output });
    else if (end) {
      const how = end.code === null ? "was ended by the system" : `failed with exit code ${end.code}`;
      const notFound = notInstalled(command, clean(printed));
      if (notFound) onResult({ ok: false, summary: `"${notFound}" was not found on this computer.`, output, notFound });
      else onResult({ ok: false, summary: `"${command}" ${how} after ${duration(end.seconds)}.`, output, failure: `$ ${command}\n${excerpt(clean(printed).trim(), MAX_FAILURE)}\n[exit code: ${end.code ?? "none"}]` });
    }
    setLive(null);
    onRunning(false);
  }

  if (commands === null) return error ? <p className="notice bad" role="alert">{error}</p> : null;
  const lines = commands.split("\n").length;
  return (
    <section className="checks">
      <h2>Checks</h2>
      <form onSubmit={run}>
        <label>
          Commands that install, build and test your project, one per line
          <textarea rows={Math.min(8, Math.max(2, lines))} value={commands} disabled={running || disabled} spellCheck={false} placeholder="npm install&#10;npm test" onChange={(e) => setCommands(e.target.value)} />
        </label>
        <p className="muted note">They run on your computer, in your project folder, up to the first one that fails. They see your files as they are now, committed or not.</p>
        <div className="actions">
          {running ? (
            <button key="stop" type="button" onClick={() => controller.current?.abort()}>Stop</button>
          ) : (
            <button key="run" className={result ? undefined : "primary"} disabled={disabled || !commands.trim()}>{result ? "Run again" : "Run checks"}</button>
          )}
          {running && <Elapsed word="Running" />}
          {result?.ok && children}
        </div>
      </form>
      {error && <p className="notice bad" role="alert">{error}</p>}
      {result && <p className={result.ok ? "outcome good" : result.failure === undefined && !result.notFound ? "outcome muted" : "outcome bad"} role="status">{result.summary}</p>}
      {result?.notFound && <p className="note">Commands are looked for in the folders of <code>PATH</code>, as it was in the terminal that started agent-factory. If <code>{result.notFound}</code> works in another terminal, stop agent-factory and start it from there, or type the full path of the program above. Otherwise, install it first.</p>}
      {(running || result) && <Output text={live ?? result!.output} />}
    </section>
  );
}

/** Follows the end of the output, unless you scrolled up. */
function Output({ text }: { text: string }) {
  const box = useRef<HTMLPreElement>(null);
  const follow = useRef(true);
  useLayoutEffect(() => {
    if (follow.current && box.current) box.current.scrollTop = box.current.scrollHeight;
  }, [text]);
  if (!text) return null;
  return (
    <pre ref={box} className="output" tabIndex={0} aria-label="Output of the checks" onScroll={(e) => { const b = e.currentTarget; follow.current = b.scrollHeight - b.scrollTop - b.clientHeight < 40; }}>{text}</pre>
  );
}
