---
id: EXEC
status: implemented
version: V1
depends_on: [ROUTE]
modules: [internal/app/execution, internal/infra/providers]
---
# Execution

Goal: run one request on the selected model, stream it, report usage, never fall back.

## Rules

- EXEC-1 MUST call only the model selected by ROUTE, through the provider adapter (ARCH-2).
- EXEC-2 MUST stream chunks when the adapter supports streaming; otherwise show the full response when complete.
- EXEC-3 Ctrl+C MUST stop the request: cancel at the provider if the adapter supports it; otherwise stop displaying output and say the provider could not be cancelled.
- EXEC-4 On error, MUST show the normalized error (`auth`, `model_unavailable`, `provider_failure`, `interrupted`). MUST NOT retry, fall back to another model, or change strategy (ARCH-6). EXEC itself never retries; the only retry in the tool is the SDD caller's second EXEC call of SDD-150.
- EXEC-5 After a successful run, MUST display model name, input tokens, output tokens, total tokens. If unavailable, say "unavailable". MUST NOT invent counts.
- EXEC-6 MUST NOT display monetary cost.
- EXEC-7 MUST send only the stripped prompt; no history, no context (ROUTE-9).
- EXEC-8 After every request (success, error, interrupted), MUST pass a record to HIST (HIST-1).
- EXEC-9 Error messages and logs MUST NOT contain API keys (SEC-1).

## Out of scope

Retries, fallback, multi-model calls, cost computation.

## Acceptance criteria

- AC1 (EXEC-4): mocked provider error shows error and calls no second model.
- AC2 (EXEC-2): mocked stream renders incrementally.
- AC3 (EXEC-3): cancel stops a mocked stream; non-cancellable adapter shows the notice.
- AC4 (EXEC-5): response without usage shows "unavailable".
- AC5 (EXEC-8): each outcome produces one history record.

## V2 amendments (draft, not implemented; D-041)

Apply only when SDD is built, after `v1.0.0` (D-022). V1 rules above stay unchanged for V1. New IDs never reuse old ones.

- EXEC-10 EXEC-7 applies to normal requests. An SDD run MAY send a prompt with file context built by SDD (SDD-41). EXEC MUST NOT add history or context of its own.
- EXEC-11 EXEC MUST accept the context size cap check result from SDD and MUST NOT enforce SDD limits itself (SDD-43).
- EXEC-12 Every other EXEC rule (EXEC-1..6, EXEC-8, EXEC-9) applies unchanged to SDD runs.
- EXEC-13 The outcome of a failed request MUST tell the caller, as a typed value, whether the failure is retryable. It is retryable only for a stream failure (PROV-26, or an `error` event or line in a stream) or a timeout (PROV-29), and not for any other error. A stop at the output limit (PROV-40) is not retryable, although it is read from the stream: the same request would hit the same limit. It MUST NOT be derived from error text, and MUST NOT change the error kinds, the messages shown (PROV-28, PROV-29) or the history record.
- EXEC-14 The outcome of a failed request MUST also tell the caller, as a typed value, whether the answer stopped at the output limit (PROV-40). It MUST NOT be derived from error text and changes no message, error kind, history record or EXEC-13 value.

- AC6 (EXEC-10): an SDD prompt with file context reaches the fake provider unchanged; a normal `/code hi` still sends exactly `hi`.
- AC7 (EXEC-13): a truncated stream, an in-stream `error` and an idle timeout are reported retryable; HTTP 401, 404, 429, 500, a refused connection, a stop at the output limit (PROV-41) and a cancel are not; the messages are unchanged.
- AC8 (EXEC-14): a stop at the output limit (PROV-41) reports the typed value; a truncated stream, a timeout and HTTP 500 do not.
