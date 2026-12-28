import type { TryEvent } from "../shared/types.ts";

async function errorOf(res: Response): Promise<Error> {
  const body = (await res.json().catch(() => null)) as { error?: string } | null;
  return new Error(body?.error ?? `The app answered with an error (HTTP ${res.status}).`);
}

async function request(method: string, path: string, body?: unknown, signal?: AbortSignal): Promise<Response> {
  let res: Response;
  try {
    res = await fetch(path, {
      method,
      ...(body !== undefined && { headers: { "content-type": "application/json" }, body: JSON.stringify(body) }),
      ...(signal && { signal }),
    });
  } catch (err) {
    if ((err as Error).name === "AbortError") throw err;
    throw new Error("agent-factory is not running any more. Start it again in the terminal, then reload this page.");
  }
  if (!res.ok) throw await errorOf(res);
  return res;
}

export async function api<T>(method: string, path: string, body?: unknown): Promise<T> {
  return (await request(method, path, body)).json() as Promise<T>;
}

/** Starts something that takes time, such as an answer of the model, and reports each event as it arrives. */
export async function ask<E extends { type: string } = TryEvent>(path: string, body: unknown, signal: AbortSignal, onEvent: (e: E | { type: "error"; message: string }) => void): Promise<void> {
  const res = await request("POST", path, body, signal);
  const reader = res.body!.pipeThrough(new TextDecoderStream()).getReader();
  let buffer = "";
  let finished = false;
  for (;;) {
    const { done, value } = await reader.read();
    if (done) break;
    buffer += value;
    const lines = buffer.split("\n");
    buffer = lines.pop() ?? "";
    for (const line of lines) {
      const event = JSON.parse(line) as E;
      if (event.type === "done" || event.type === "error") finished = true;
      onEvent(event);
    }
  }
  if (!finished) onEvent({ type: "error", message: "agent-factory stopped before this was finished." });
}
