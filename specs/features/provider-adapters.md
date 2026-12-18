---
id: PROV
status: implemented
version: V1
depends_on: [CFG, META, EXEC]
modules: [internal/infra/providers, internal/app/configuration, cmd/agent-factory]
---
# Provider adapters

Goal: ship built-in adapters so a routed request really reaches an Anthropic, OpenAI-compatible, or Ollama model, streams its answer, reports usage, and fails with a readable message.

## Rules

### Configuration (provider and model entries in `models.json`)

- PROV-1 Each provider entry MUST have a `type` field with one of `anthropic`, `openai`, `ollama`. A missing or unknown `type` MUST be a validation problem naming the field path (CFG-5). The tool MUST NOT infer the type from the provider name (D-019).
- PROV-2 A provider entry MAY have `baseUrl`. If absent, the default MUST be: `anthropic` `https://api.anthropic.com`, `openai` `https://api.openai.com/v1`, `ollama` `http://localhost:11434`.
- PROV-3 `baseUrl` MUST be an absolute `http` or `https` URL with a host and no query or fragment. Otherwise it is a validation problem (CFG-5). A trailing `/` MUST be ignored.
- PROV-4 `apiKey` MUST be optional for every type. An empty or absent key MUST NOT be a validation problem.
- PROV-5 SHOULD warn at load when a provider of type `anthropic` has no `apiKey`, or when the `openai` type uses the default `baseUrl` and has no `apiKey`.
- PROV-6 SHOULD warn at load when `apiKey` is set and `baseUrl` is `http` with a host that is not loopback (`localhost`, `127.0.0.0/8`, `::1`): the key would be sent unencrypted. The warning MUST NOT contain the key (SEC-1).
- PROV-7 A provider entry MAY have `timeoutSeconds`: an integer from 1 to 3600. Other values are a validation problem (CFG-5). It replaces the default for both timeouts in PROV-20.
- PROV-8 A model entry MAY have `model`: the exact model name sent to the provider API. If absent, the model `id` MUST be sent unchanged. An empty string is a validation problem.
- PROV-9 A model entry MAY have `maxOutputTokens`: a positive integer. Other values are a validation problem (CFG-5).

### Wiring

- PROV-10 At startup and after each successful `/refresh` (REFRESH-3), MUST register one execution adapter and one metadata adapter per provider entry of the active configuration, built from that entry's `type`, `baseUrl`, `apiKey` and `timeoutSeconds`. Adapters from the previous configuration MUST NOT be used afterwards.
- PROV-11 Adapters MUST use plain `net/http` and the standard library only. No provider SDK (D-017, DEP-1). Types from adapter code MUST NOT leave `internal/infra/providers` (ARCH-9).
- PROV-12 Every execution adapter MUST implement streaming (EXEC-2) and provider cancel (EXEC-3).

### Requests

- PROV-13 `anthropic` MUST send `POST {baseUrl}/v1/messages` with headers `x-api-key` (only when `apiKey` is set), `anthropic-version: 2023-06-01`, `content-type: application/json`, and body `{"model", "max_tokens", "stream": true, "messages": [{"role": "user", "content": <prompt>}]}`.
- PROV-14 `anthropic` MUST send `max_tokens` = the model's `maxOutputTokens` if set, else `8192`.
- PROV-15 `openai` MUST send `POST {baseUrl}/chat/completions` with header `Authorization: Bearer <apiKey>` (only when `apiKey` is set) and body `{"model", "stream": true, "stream_options": {"include_usage": true}, "messages": [{"role": "user", "content": <prompt>}]}`, plus `max_tokens` only when `maxOutputTokens` is set. If a server rejects `stream_options`, the request fails as PROV-28; it MUST NOT be re-sent without it (EXEC-4).
- PROV-16 `ollama` MUST send `POST {baseUrl}/api/chat` with body `{"model", "stream": true, "messages": [{"role": "user", "content": <prompt>}]}`, plus `options.num_predict` only when `maxOutputTokens` is set. It MUST send `Authorization: Bearer <apiKey>` only when `apiKey` is set.
- PROV-17 Each request MUST contain exactly one user message with the stripped prompt and nothing else: no system prompt, no earlier messages (EXEC-7, D-008).
- PROV-18 Requests MUST send `User-Agent: agent-factory/<version>` (DOC-11).
- PROV-19 The API key MUST be sent only in a request header to the configured `baseUrl`. It MUST NOT appear in a URL. Adapters MUST NOT follow HTTP redirects; a `3xx` response is a failure (PROV-28).
- PROV-20 A request MUST fail with the timeout message (PROV-29) when no response headers arrive within the first-byte timeout, or no stream data arrives within the idle timeout after that. Both default to 60 seconds (or `timeoutSeconds`, PROV-7). There MUST NOT be a cap on total request duration.
- PROV-21 SHOULD honor the standard `HTTPS_PROXY`, `HTTP_PROXY` and `NO_PROXY` environment variables.

### Streaming and usage

- PROV-22 `anthropic` MUST read the SSE stream: each `content_block_delta` with a `text_delta` is one chunk. `input_tokens` comes from `message_start`, `output_tokens` from the last `message_delta`. Other event and delta types (for example thinking) MUST be ignored; `delta.stop_reason` of `message_delta` is read for PROV-39. An `error` event MUST end the request as a failure (PROV-28).
- PROV-23 `openai` MUST read the SSE stream: each non-empty `choices[0].delta.content` is one chunk; `data: [DONE]` ends the stream (V2: a clean close can also end it, PROV-43); `choices[0].finish_reason` is read for PROV-39 and PROV-43. Usage comes from `usage.prompt_tokens`, `usage.completion_tokens`, `usage.total_tokens` when a chunk includes them.
- PROV-24 `ollama` MUST read the NDJSON stream: each non-empty `message.content` is one chunk. The line with `"done": true` ends the stream; usage comes from its `prompt_eval_count` and `eval_count`; its `done_reason` is read for PROV-39. A line with an `error` field MUST end the request as a failure (PROV-28).
- PROV-25 Total tokens MUST be the provider's total when given, else input + output when both are known, else unavailable. A count the provider did not return MUST stay unavailable (EXEC-5).
- PROV-26 A stream that ends before its end marker (`message_stop`, `[DONE]`, `done: true`), or with a line that cannot be decoded, MUST be a failure (PROV-28). Text already shown stays on screen. V2: for `openai`, PROV-43 adds a second way to end; a stream that received the output-limit signal fails as PROV-40 and PROV-42 say instead.
- PROV-27 Cancelling the request context MUST close the HTTP connection. `Cancel()` MUST return nil once the connection is closed, so no "could not be cancelled" notice appears (EXEC-3).

### Error mapping

- PROV-28 Adapter errors MUST map to the existing kinds only (EXEC-4, D-018), with a readable reason that names the provider:

  | Condition | Kind | Reason (shape) |
  |---|---|---|
  | HTTP 401, 403 | `auth` | `provider "<name>" rejected the API key (HTTP <n>); check providers.<name>.apiKey in models.json` |
  | HTTP 404, or the provider says the model does not exist | `model_unavailable` | `provider "<name>" has no model "<model>"`; for `ollama` add `run: ollama pull <model>` |
  | HTTP 429 | `provider_failure` | `rate limited by "<name>" (HTTP 429)`, plus `retry after <Retry-After>` when the header is present |
  | HTTP 5xx, 529 (Anthropic overloaded) | `provider_failure` | `"<name>" returned HTTP <n>: <provider message>` |
  | other HTTP 4xx, 3xx | `provider_failure` | `"<name>" returned HTTP <n>: <provider message>` |
  | connection refused, DNS, TLS error | `provider_failure` | `cannot reach "<name>" at <baseUrl>: <cause>`; for `ollama` add `is Ollama running?` |
  | `error` event or line in a stream, PROV-26 | `provider_failure` | `"<name>" stream failed: <provider message or "ended early">` |
  | output-limit signal (PROV-39, V2) | `provider_failure` | `"<name>" stopped at the output limit; raise maxOutputTokens for this model or use a model with a larger context` |
  | context cancelled | `interrupted` | (EXEC-3) |

- PROV-29 A timeout from PROV-20 MUST be `provider_failure` with reason `no response from "<name>" for <n>s`.
- V2: see EXEC-13 for which failures are retryable (D-065).
- PROV-30 The provider message MUST be taken from the response's error field when one is present (Anthropic `error.message`, OpenAI `error.message`, Ollama `error`), else from the raw body. It MUST be cut to 300 characters, and control characters other than space (ANSI escapes included) MUST be removed before display.
- PROV-31 Adapters MUST read at most 64 KiB of an error response body.
- PROV-32 Error reasons MUST NOT contain the API key, even when the provider echoes it back (SEC-1).

### Metadata (META-2)

- PROV-33 `anthropic` metadata MUST call `GET {baseUrl}/v1/models/{model}`. Success returns empty API metadata (the endpoint has no capabilities, speed, or pricing; META-4).
- PROV-34 `openai` metadata MUST call `GET {baseUrl}/models` and look for the model name. Absent from the list is a fetch failure (META-8). If the list entry has `pricing.prompt` and `pricing.completion` as non-negative decimal strings (USD per token, as OpenRouter returns), MUST set `inputPer1M` and `outputPer1M` to those values × 1,000,000. Otherwise pricing MUST stay unknown.
- PROV-35 `openai` metadata SHOULD call `GET {baseUrl}/models` at most once per provider per load or refresh.
- PROV-36 `ollama` metadata MUST call `POST {baseUrl}/api/show` with `{"model": <model>}`. Success returns empty API metadata.
- PROV-37 Metadata adapters MUST NOT return capabilities or speed: no built-in provider returns them in our vocabulary (META-4). A metadata failure uses the PROV-28 reasons and follows META-8.
- PROV-38 Metadata fetches MUST use the timeouts from PROV-20 (META-8 also applies its own bound).

### Output limit and end of stream (V2, issue #51, D-068)

- PROV-39 The output-limit signal MUST be recognized as: `anthropic`, a `message_delta` event with `delta.stop_reason: "max_tokens"`; `openai`, a chunk with `choices[0].finish_reason: "length"`; `ollama`, the `"done": true` line with `done_reason: "length"`.
- PROV-40 A stream that carries the output-limit signal MUST end as a failure of kind `provider_failure` with the PROV-28 output-limit reason, for every request, normal and `/sdd` alike. Text already streamed stays on screen.
- PROV-41 The PROV-40 failure MUST NOT be retryable (EXEC-13).
- PROV-42 Once the output-limit signal is received, the PROV-40 reason MUST replace any later early end, undecodable data, read error, `error` event or line, or timeout. A cancel by the user stays `interrupted` (EXEC-3).
- PROV-43 `openai`: after `choices[0].finish_reason: "stop"`, a clean close of the stream MUST count as its end, with or without `data: [DONE]`. No other `finish_reason` value ends the stream this way (`length` fails as PROV-40). A read error or an idle timeout before the close is still a failure (PROV-26, PROV-29).
- PROV-44 `openai`: a `finish_reason` of any value MUST NOT stop the reading; the adapter MUST read up to `data: [DONE]` or the end of the stream, so a later usage chunk is used.
- PROV-45 `openai`: a stream that closes with neither a `stop` or `length` finish reason nor `data: [DONE]` MUST fail as `ended early` (PROV-26) and stays retryable (EXEC-13).

### Failure signals (V2, issue #65, D-072)

- PROV-46 Every execution adapter MUST set the EXEC-17 typed values: rate limit for HTTP 429; server error for HTTP 500 to 599; timeout for PROV-20; unreachable for connection refused, DNS and TLS errors; stream failure for an `error` event or line or PROV-26. For a 429, the wait is read from `Retry-After` as a non-negative whole number of seconds or an HTTP date (time from when the response headers arrived, before the body is read; 0 when past). Absent or any other value means no wait value. The PROV-28 and PROV-29 reasons are unchanged. Once an error status is received, it decides the kind, reason and typed value, even when the response body then stalls past the PROV-20 idle timeout.

### Rate-limit headers (V2, issue #66, D-073)

- PROV-47 An execution adapter MUST report, as soon as the response headers arrive, so that a later failure or cancel does not lose them, the remaining value and the limit for `requests` and for `tokens` read from the response headers, for any HTTP status. The headers are, for `anthropic`, `anthropic-ratelimit-<unit>-remaining` and `anthropic-ratelimit-<unit>-limit`; for `openai`, `x-ratelimit-remaining-<unit>` and `x-ratelimit-limit-<unit>`. `ollama` reports none. A header that is absent or not a non-negative whole number MUST be treated as not given, with no error or warning. The values MUST NOT change the outcome of the request.

### Usage endpoint (V2, issue #67, D-074)

- PROV-48 For a provider with a `usage` block (CFG-17), the usage endpoint call MUST be one `GET` with no body, to `usage.path` resolved from the root of the `baseUrl` host: same scheme, host and port, without the path part of `baseUrl`. It MUST send the provider type's authentication headers (PROV-13, PROV-15, PROV-16; for `anthropic`, `anthropic-version` too) and PROV-18. PROV-10, PROV-19 (no redirect followed) and PROV-21 apply. It MUST NOT be retried.
- PROV-49 The whole call, from sending to the end of the body, MUST be limited to 10 seconds. `timeoutSeconds` (PROV-7) and PROV-20 do not apply. Cancelling the context MUST close the connection.
- PROV-50 At most 1 MiB of the body MUST be accepted, counted after any decompression. A larger body is a failure; no part of it is used.
- PROV-51 A failed call MUST give one of these reasons, without any text from the response body (USAGE-32). PROV-30 and PROV-32 apply to `<cause>`.

  | Condition | Reason |
  |---|---|
  | HTTP 3xx | `HTTP <n> (redirects are not followed)` |
  | any other status outside 200 to 299 | `HTTP <n>` |
  | PROV-49 limit reached | `no complete answer within 10s` |
  | PROV-50 limit passed | `answer larger than 1 MiB` |
  | body that is not exactly one JSON value | `answer is not valid JSON` |
  | connection refused, DNS, TLS or read error | `cannot read it: <cause>` |
  | no mapping finds its items (PROV-53) | `no list at mappings[<i>].items`, for the first mapping |

- PROV-52 Values MUST be read by following each dotted path (CFG-20) inside the item. An absent key or a `null` on the way is a missing value; anything other than an object on the way is a value of the wrong type. The accepted types are:
  - count fields: a JSON number that is whole, not negative and fits a signed 64-bit integer;
  - `model`: non-empty text;
  - `resetAt`: RFC 3339 text, or a JSON number that is whole, from 0 to 253402300799, read as Unix seconds.
- PROV-53 The items of a mapping MUST be the elements of the list at `items`. Without `items`, they are the elements of the response when it is a list, else the response itself as the only item. When `items` does not lead to a list, that mapping has no items; if another mapping has found its items, the call succeeds with the warning `usage endpoint of "<provider>": no list at mappings[<i>].items`. An empty list is a list. An element that is not an object has only wrong-type values.

## Clarifications

- The usage endpoint rules (PROV-48..53) are the same for every provider type and API format: what differs comes only from `models.json`. Some providers accept only a special key on their usage endpoint; with a key that is refused, `/usage` shows `HTTP 401` or `HTTP 403`.
- Millisecond timestamps are above the `resetAt` range, so they are a wrong type, not a date far in the future.

- Example provider entries:

  ```json
  "providers": {
    "anthropic":  { "type": "anthropic", "apiKey": "sk-ant-..." },
    "openrouter": { "type": "openai", "baseUrl": "https://openrouter.ai/api/v1", "apiKey": "sk-or-..." },
    "lmstudio":   { "type": "openai", "baseUrl": "http://localhost:1234/v1" },
    "local":      { "type": "ollama", "timeoutSeconds": 300 }
  },
  "models": [
    { "id": "or/sonnet", "provider": "openrouter", "model": "anthropic/claude-sonnet-5-5" },
    { "id": "qwen", "provider": "local", "model": "qwen3:32b", "maxOutputTokens": 4096 }
  ]
  ```

- `type: openai` covers OpenAI, OpenRouter, Groq, Mistral, DeepSeek, Together, vLLM, LM Studio and any server that implements `/chat/completions` with SSE streaming. Provider-specific features are out of scope.
- "Model name" in PROV-13..16 and PROV-33..36 means the `model` field (PROV-8), else the `id`.
- Unknown fields stay rejected (CONV-5); `type`, `baseUrl`, `timeoutSeconds`, `model`, `maxOutputTokens` become known fields.
- Provider responses are untrusted (SEC-3): decode into typed structs; ignore unknown fields in provider JSON (providers add fields often), but reject wrong types for the fields we read.

## Out of scope

- Retries, backoff, fallback to another model or provider (ARCH-6). V2: adapters only report the failure (PROV-46); EXEC-18 and EXEC-19 act on it.
- Handling other stop reasons (`content_filter`, `refusal`, `model_context_window_exceeded`): they end as before.
- Tools/function calling, images, files, JSON mode, temperature or other sampling options.
- System prompts, multi-turn messages (D-008).
- Provider-native features beyond the three APIs above (Bedrock, Vertex, Azure-specific auth, Gemini native API).
- Reading API keys from environment variables or keychains.
- Automatic model discovery from `/models` listings (roadmap).
- Cost display (EXEC-6).

## Acceptance criteria

All tests use `httptest` servers; no network, no real keys (TEST-2, ARCH-8).

- AC1 (PROV-1): provider `{"apiKey": "x"}` with no `type` produces the problem `models.json providers.p.type: must be one of anthropic, openai, ollama`; the app still starts.
- AC2 (PROV-2,3): `type: ollama` with no `baseUrl` sends requests to `http://localhost:11434`; `baseUrl: "ftp://h"` and `baseUrl: "https://h/v1?x=1"` are validation problems; `https://h/v1/` sends to `https://h/v1/chat/completions`.
- AC3 (PROV-5): `type: anthropic` without `apiKey` loads with a warning; the model is still listed.
- AC4 (PROV-6): `apiKey: "sk-secret"` with `baseUrl: "http://10.0.0.5:8000/v1"` warns about unencrypted sending and the output contains no `sk-secret`; with `http://localhost:8000/v1` there is no warning.
- AC5 (PROV-7,20,29): `timeoutSeconds: 1` and a fake server that sends headers, one chunk, then stalls: the chunk is shown, then the error `provider_failure: no response from "p" for 1s`. A fake that sends a chunk every 0.5s for 3s finishes successfully.
- AC6 (PROV-8): model `{"id": "or/sonnet", "model": "anthropic/claude-x"}` sends `"model": "anthropic/claude-x"`; a model without `model` sends its `id`.
- AC7 (PROV-13,14,17): a fake Anthropic server receives exactly the documented path, headers, `max_tokens: 8192`, and a single user message equal to the stripped prompt; with `maxOutputTokens: 1000` it receives `1000`.
- AC8 (PROV-15): the fake OpenAI server receives `stream_options.include_usage: true`, no `max_tokens` when unset, and no `Authorization` header when `apiKey` is absent.
- AC9 (PROV-22,25): a recorded Anthropic stream (`message_start` input 12, two text deltas "Hel" "lo", a thinking delta, `message_delta` output 5, `message_stop`) shows "Hello" in two chunks and usage 12/5/17.
- AC10 (PROV-23,25): an OpenAI stream with no usage chunk shows the text and usage "unavailable"; with a usage chunk 3/4/7 shows 3/4/7.
- AC11 (PROV-24): an Ollama NDJSON stream ending `{"done":true,"prompt_eval_count":8,"eval_count":2}` shows usage 8/2/10.
- AC12 (PROV-26): an OpenAI stream closed before `[DONE]` gives `provider_failure: "p" stream failed: ended early`, and the text received so far stays visible.
- AC13 (PROV-27): Ctrl+C during a fake stream closes the server-side connection (the handler sees its request context done), the result is `interrupted`, and no "could not be cancelled" notice appears.
- AC14 (PROV-28): fake responses 401, 404, 429 with `Retry-After: 20`, 500, 529 and a refused connection map to `auth`, `model_unavailable`, `provider_failure` (with `retry after 20`), `provider_failure` ×2, `provider_failure: cannot reach ...`. Each request reaches the server exactly once (no retry).
- AC15 (PROV-19): a fake that answers 302 to another host: the second host receives no request and the result is `provider_failure`.
- AC16 (PROV-30,31,32): an error body of 1 MiB containing `\x1b[31m` and the API key: the displayed reason is at most 300 characters, has no ESC character, and does not contain the key.
- AC17 (PROV-33,36,37): metadata for an existing Anthropic or Ollama model succeeds with empty capabilities, speed, pricing; a 404 gives the META-8 warning naming the model.
- AC18 (PROV-34,35): an OpenRouter-shaped list with `pricing: {"prompt": "0.000003", "completion": "0.000015"}` gives `inputPer1M: 3`, `outputPer1M: 15`; a list without pricing gives unknown pricing; two models on the same provider cause one `GET /models`.
- AC19 (PROV-10): after `/refresh` changes a provider's `baseUrl` from fake server A to fake server B, the next request reaches B only.
- AC20 (PROV-11): `go list -deps ./...` shows no provider SDK module.
- AC21 (PROV-39,40,41, V2): for each type, a fake streams "Hel", then its output-limit signal and its normal end marker: the result is `provider_failure: "p" stopped at the output limit; raise maxOutputTokens for this model or use a model with a larger context`, "Hel" stays visible, the failure is not retryable and the server receives exactly one request.
- AC22 (PROV-39, V2): for each type, a normal ending (`end_turn` for `anthropic`, `stop` for `openai` and `ollama`) succeeds as before.
- AC23 (PROV-43, V2): an `openai` stream with `finish_reason: "stop"`, then a clean close without `[DONE]`, succeeds with its full text.
- AC24 (PROV-44, V2): an `openai` stream with `finish_reason: "stop"`, then a usage chunk 3/4/7, succeeds with usage 3/4/7, with and without `[DONE]`.
- AC25 (PROV-45, V2): an `openai` stream with no `stop` or `length` finish reason (none, `null`, `""`, `content_filter` or `error`) that closes without `[DONE]` gives `provider_failure: "p" stream failed: ended early`, retryable.
- AC26 (PROV-42, V2): an `openai` stream with `finish_reason: "length"` that closes without `[DONE]` gives the output-limit reason, not `ended early`; so does an `error` chunk or an idle timeout after the signal. A cancel after the signal gives `interrupted`.
- AC27 (PROV-46): for each adapter, 429 with `Retry-After: 5` and with an HTTP date 5s ahead give a 5s wait; a past date gives 0s; no header, `soon` and `-1` give none; 500, a timeout, a refused connection and a truncated stream set their typed value; 401 and 404 set none.
- AC28 (PROV-47): an `openai` fake sending `x-ratelimit-remaining-requests: 49` and `x-ratelimit-limit-requests: 60` reports 49 and 60 for requests and nothing for tokens, on a 200 and on a 429; an `anthropic` fake does the same with its own header names. No header, `many` and `-1` report nothing and the request still succeeds. An `ollama` fake sending the `openai` headers reports nothing.
- AC29 (PROV-47, PROV-46): for each adapter, a 429 whose `Retry-After` is a date 5s ahead and whose body stalls 1.5s reports on arrival of the headers, before the stall ends, and gives a wait counted from then, not from the end of the body.
- AC30 (PROV-48): `baseUrl` `<fake>/api/v1` and path `/v1/usage?period=day` send `GET /v1/usage?period=day` to the fake, with no body, the `User-Agent`, and `Authorization: Bearer <key>` for `openai` and `ollama` or `x-api-key` and `anthropic-version` for `anthropic`; without `apiKey`, no key header.
- AC31 (PROV-48, PROV-51): a 302 to a second fake gives `HTTP 302 (redirects are not followed)` and the second fake receives no request. 401, 404, 429 and 500 give `HTTP <n>`, one request each, and the body text is not in the reason.
- AC32 (PROV-49): with the limit shortened for the test, a fake that sends no headers, and one that sends a byte at a time without ending, both fail with the timeout reason; `timeoutSeconds: 300` changes nothing.
- AC33 (PROV-50, PROV-51): a valid JSON body of exactly 1 MiB is accepted; one byte more gives `answer larger than 1 MiB`, also when sent compressed below 1 MiB. `{"a":`, an empty body, `<html>` and `{} {}` give `answer is not valid JSON`.
- AC34 (PROV-52): for a count, `0`, `12` and `1.2e3` are read as 0, 12 and 1200; `-1`, `1.5`, `"12"`, `true`, `{}` and `1e30` are a wrong type; `null` and an absent key are missing. For the path `tokens.used`, `{"tokens": 5}` is a wrong type and `{}` is missing.
- AC35 (PROV-52): `"2026-12-18T14:00:00Z"`, `"2026-12-18T15:00:00+01:00"` and `1797602400` are the same reset time; `"tomorrow"`, `"1797602400"` and `1797602400000` are a wrong type.
- AC36 (PROV-53): `items: "data.rows"` reads `{"data": {"rows": [{}, {}]}}` as two items; with no `items`, `[{}, {}]` is two items and `{}` is one; `{"data": 5}` with the only mapping on `data` fails with `no list at mappings[0].items`; with a second mapping that finds its list, the call succeeds with one warning.
