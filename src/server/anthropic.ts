import Anthropic from "@anthropic-ai/sdk";
import type { AnswerStats } from "../shared/types.ts";
import { IdleError, ModelError, statusError } from "./errors.ts";
import type { ChatHandlers, ModelList, Server } from "./model.ts";
import type { StoredConnection } from "./settings.ts";

/** Anthropic's Messages API, through its own client. */

/** Enough for a long answer with its reasoning. A model's own lower limit wins. */
const MAX_TOKENS = 64_000;
/** fetch gives up on a silent connection after five minutes, whatever is asked of it. */
const MAX_WAIT = 5 * 60_000;
const UNFINISHED = "The answer stopped before it was finished. Try again.";

function client({ baseUrl, apiKey }: { baseUrl: string; apiKey?: string }, timeout: number): Anthropic {
  return new Anthropic({
    baseURL: baseUrl,
    // Always a value: without one the client would pick up a key from the environment that nobody chose here (R6).
    apiKey: apiKey ?? "none",
    timeout,
    streamIdleTimeout: timeout,
    maxRetries: 1,
    logLevel: "off",
  });
}

/** Gives the client's errors the shape the rest of the app explains. */
function translate(err: unknown, c: { baseUrl: string; model?: string; apiKey?: string }, wait: number): unknown {
  if (err instanceof Anthropic.APIConnectionTimeoutError) return new IdleError(wait);
  if (err instanceof Anthropic.APIConnectionError) {
    // fetch wraps the real reason once or twice
    let cause: unknown = err.cause ?? err;
    while ((cause as Error).cause instanceof Error) cause = (cause as Error).cause;
    return /^UND_ERR_(HEADERS|BODY)_TIMEOUT$/.test(String((cause as NodeJS.ErrnoException).code)) ? new IdleError(wait) : cause;
  }
  if (err instanceof Anthropic.APIUserAbortError) return err;
  // Not an answer from the API: the client could not put the message together.
  if (err instanceof Anthropic.AnthropicError && !(err instanceof Anthropic.APIError)) return new ModelError(UNFINISHED);
  if (!(err instanceof Anthropic.APIError)) return err;
  if (err.status === undefined) return new ModelError(`The model server stopped: ${err.apiMessage?.slice(0, 300) || "no reason given"}`);
  return statusError(err.status, err.error ? JSON.stringify(err.error) : "", c);
}

export async function listModels(server: Server, timeout: number, signal: AbortSignal): Promise<ModelList> {
  try {
    const models: ModelList["models"] = [];
    for await (const m of client(server, timeout).models.list({ limit: 1000 }, { signal })) {
      if (m.lifecycle === "retired") continue;
      models.push({ id: m.id, ...(m.max_input_tokens && { contextLength: m.max_input_tokens }) });
    }
    return { models };
  } catch (err) {
    throw translate(err, server, timeout);
  }
}

export async function chat(c: StoredConnection, prompt: string, h: ChatHandlers, idleTimeout: number): Promise<AnswerStats> {
  const wait = Math.min(idleTimeout, MAX_WAIT);
  const api = client(c, wait);
  try {
    // Models differ in how much they may write and whether they take this kind of reasoning, so ask first.
    const model = await api.models.retrieve(c.model, undefined, { signal: h.signal });
    const started = performance.now();
    const seconds = () => (performance.now() - started) / 1000;
    let first: number | undefined;
    const stream = api.messages.stream(
      {
        model: c.model,
        max_tokens: Math.min(MAX_TOKENS, model.max_tokens ?? MAX_TOKENS),
        messages: [{ role: "user", content: prompt }],
        ...(model.capabilities?.thinking.types.adaptive.supported && { thinking: { type: "adaptive", display: "summarized" } }),
      },
      { signal: h.signal },
    );
    for await (const event of stream) {
      // Some models show their reasoning only once it is complete, so the start of a block is what counts.
      if (event.type === "content_block_start") first ??= seconds();
      if (event.type !== "content_block_delta") continue;
      if (event.delta.type === "text_delta") h.onText(event.delta.text);
      if (event.delta.type === "thinking_delta" && event.delta.thinking) h.onThinking(event.delta.thinking);
    }
    const { stop_reason, usage } = await stream.finalMessage();
    if (stop_reason === "refusal") throw new ModelError("The model declined to answer this message. Word it differently, or pick another model.");
    if (stop_reason === "max_tokens" || stop_reason === "model_context_window_exceeded") {
      throw new ModelError("The answer was cut off: the model reached its length limit. Ask for something shorter.");
    }
    if (!stop_reason) throw new ModelError(UNFINISHED);
    return {
      seconds: seconds(),
      ...(first !== undefined && { firstTokenSeconds: first }),
      promptTokens: usage.input_tokens,
      answerTokens: usage.output_tokens,
    };
  } catch (err) {
    throw translate(err, c, wait);
  }
}
