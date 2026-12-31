/** An error whose message is written for the person using the app. */
export class ModelError extends Error {}

/** Something in the request or the project that the person can put right. */
export class UserError extends Error {
  readonly status: number;
  constructor(status: number, message: string) {
    super(message);
    this.status = status;
  }
}

/** The server was silent for too long. */
export class IdleError extends Error {
  readonly wait: number;
  /** @param wait how long, in milliseconds */
  constructor(wait: number) {
    super();
    this.wait = wait;
  }
}

/** Turns a network failure into something the person can act on (R11). */
export function explain(err: unknown, baseUrl: string): Error {
  if (err instanceof ModelError || (err as Error).name === "AbortError") return err as Error;
  const host = new URL(baseUrl).host;
  if (err instanceof IdleError) {
    const wait = err.wait >= 60_000 ? `${Math.round(err.wait / 60_000)} minutes` : `${Math.round(err.wait / 1000)} seconds`;
    return new ModelError(`${host} sent nothing for ${wait}. Check that the model server is still working, then try again.`);
  }
  const code = (err as NodeJS.ErrnoException).code;
  if (code === "ECONNREFUSED") return new ModelError(`Nothing is listening at ${host}. Start the model server, then try again.`);
  if (code === "ENOTFOUND" || code === "EAI_AGAIN") return new ModelError(`The address ${host} was not found. Check the spelling.`);
  if (code === "ECONNRESET") return new ModelError(`${host} closed the connection before it finished. It may have run out of memory; check its window or log.`);
  return new ModelError(`Could not reach ${host}: ${(err as Error).message}`);
}

/** The message and code of an error answer, in the shapes the providers use. */
export function serverMessage(body: string): { message: string; code: string } {
  try {
    let data = JSON.parse(body) as unknown;
    if (Array.isArray(data)) data = data[0]; // Gemini
    const e = (data as { error?: unknown }).error;
    if (typeof e === "string") return { message: e, code: "" };
    if (e && typeof e === "object") {
      const o = e as { message?: unknown; code?: unknown; type?: unknown };
      return { message: String(o.message ?? ""), code: `${o.code ?? ""} ${o.type ?? ""}` };
    }
    const { message, detail } = data as { message?: unknown; detail?: unknown }; // Mistral, FastAPI
    if (typeof message === "string") return { message, code: "" };
    if (typeof detail === "string") return { message: detail, code: "" };
  } catch {
    // not JSON: fall through to the raw text
  }
  return { message: body.trim(), code: "" };
}

export function statusError(status: number, body: string, c: { baseUrl: string; model?: string; apiKey?: string }): ModelError {
  const host = new URL(c.baseUrl).host;
  let { message, code } = serverMessage(body);
  if (c.apiKey) message = message.replaceAll(c.apiKey, "[key]");
  message = message.slice(0, 300);
  const said = message ? ` (${message})` : "";
  if (status === 401 || (status === 400 && /valid api key|api key not valid|invalid api key/i.test(message))) {
    return new ModelError(`${host} rejected the API key. Check it for a typing mistake, or enter another one.`);
  }
  if (status === 402 || /insufficient_quota|billing_error/.test(code) || /credit balance|insufficient (balance|credit)/i.test(message)) {
    return new ModelError(`Your account at ${host} has no credit left for this model. Add credit there, or pick another model.${said}`);
  }
  if (status === 403) return new ModelError(`${host} refused the request. Check that your API key may use this model.${said}`);
  if (code.includes("context_length_exceeded") || /context.{0,20}(length|window|exceed)|prompt is too long/i.test(message)) {
    return new ModelError(`The message is too long for this model. Shorten it, or use a model or server setting with a larger context.${said}`);
  }
  if (status === 404) {
    return new ModelError(c.model ? `${host} cannot answer with "${c.model}". Choose Change model and pick another.${said}` : `${host} answers, but not like a model server. Check the address.`);
  }
  if (status === 429) return new ModelError(`${host} is busy or over its limit. Wait a moment, then try again.${said}`);
  if (status === 503 || status === 529) return new ModelError(`${host} is overloaded, or still loading its model. Wait a moment, then try again.`);
  return new ModelError(`${host} answered with an error (HTTP ${status})${message ? `: ${message}` : "."}`);
}
