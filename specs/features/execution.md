---
id: EXEC
status: implemented
version: V1
depends_on: [ROUTE]
modules: [internal/app/execution, internal/infra/providers]
---
# Execution

Goal: run one request on the selected model, stream it, report usage, never fall back unless the command opted in (D-072).

## Rules

- EXEC-1 MUST call only the model selected by ROUTE, through the provider adapter (ARCH-2). V2: "selected" means a model of the ROUTE-15 list, one per attempt (EXEC-16).
- EXEC-2 MUST stream chunks when the adapter supports streaming; otherwise show the full response when complete.
- EXEC-3 Ctrl+C MUST stop the request: cancel at the provider if the adapter supports it; otherwise stop displaying output and say the provider could not be cancelled.
- EXEC-4 On error, MUST show the normalized error (`auth`, `model_unavailable`, `provider_failure`, `interrupted`). MUST NOT retry, fall back to another model, or change strategy (ARCH-6). V2: the only exceptions are EXEC-18 and EXEC-19, when `failover` is true, and the SDD caller's second EXEC call of SDD-150, when it is not (SDD-185).
- EXEC-5 After a successful run, MUST display model name, input tokens, output tokens, total tokens. If unavailable, say "unavailable". MUST NOT invent counts.
- EXEC-6 MUST NOT display monetary cost.
- EXEC-7 MUST send only the stripped prompt; no history, no context (ROUTE-9).
- EXEC-8 After every request (success, error, interrupted), MUST pass a record to HIST (HIST-1).
- EXEC-9 Error messages and logs MUST NOT contain API keys (SEC-1).

## Out of scope

Retries and fallback other than EXEC-15..24, parallel calls other than separate model runs under SDD-188..198, multi-model calls, cost computation.

## Acceptance criteria

- AC1 (EXEC-4): mocked provider error shows error and calls no second model.
- AC2 (EXEC-2): mocked stream renders incrementally.
- AC3 (EXEC-3): cancel stops a mocked stream; non-cancellable adapter shows the notice.
- AC4 (EXEC-5): response without usage shows "unavailable".
- AC5 (EXEC-8): each outcome produces one history record.

## V2 amendments (implemented with SDD; D-041)

These apply with SDD (V2). The V1 rules above stay unchanged for V1. New IDs never reuse old ones.

- EXEC-10 EXEC-7 applies to normal requests. An SDD run MAY send a prompt with file context built by SDD (SDD-41). EXEC MUST NOT add history or context of its own.
- EXEC-11 EXEC MUST accept the context size cap check result from SDD and MUST NOT enforce SDD limits itself (SDD-43).
- EXEC-12 Every other EXEC rule (EXEC-1..6, EXEC-8, EXEC-9) applies unchanged to SDD runs.
- EXEC-13 The outcome of a failed request MUST tell the caller, as a typed value, whether the failure is retryable. It is retryable only for a stream failure (PROV-26, or an `error` event or line in a stream) or a timeout (PROV-29), and not for any other error. A stop at the output limit (PROV-40) is not retryable, although it is read from the stream: the same request would hit the same limit. It MUST NOT be derived from error text, and MUST NOT change the error kinds, the messages shown (PROV-28, PROV-29) or the history record.
- EXEC-14 The outcome of a failed request MUST also tell the caller, as a typed value, whether the answer stopped at the output limit (PROV-40). It MUST NOT be derived from error text and changes no message, error kind, history record or EXEC-13 value.

- AC6 (EXEC-10): an SDD prompt with file context reaches the fake provider unchanged; a normal `/code hi` still sends exactly `hi`.
- AC7 (EXEC-13): a truncated stream, an in-stream `error` and an idle timeout are reported retryable; HTTP 401, 404, 429, 500, a refused connection, a stop at the output limit (PROV-41) and a cancel are not; the messages are unchanged.
- AC8 (EXEC-14): a stop at the output limit (PROV-41) reports the typed value; a truncated stream, a timeout and HTTP 500 do not.

### Limited wait and failover (D-072, issue #65)

- EXEC-15 When `failover` is absent or false, a request MUST make one call to the first listed model, with the same output as before D-072: no wait, switch or summary line. The one exception is an error status with a stalled body (PROV-46).
- EXEC-16 An attempt is one request to one model and passes one record to HIST (EXEC-8). With `failover: true`, the models of ROUTE-15 are tried in order, each in one turn: one attempt, plus at most one more by EXEC-19. Every attempt MUST send the same prompt (EXEC-7, EXEC-10).
- EXEC-17 The outcome of a failed attempt MUST tell, as typed values, whether it was a rate limit (HTTP 429) and its wait when one was readable, an HTTP 5xx, a timeout, an unreachable provider or a stream failure (PROV-46). They MUST NOT be derived from error text and change no message, error kind, history record, EXEC-13 or EXEC-14 value. A 429 stays not retryable for EXEC-13.
- EXEC-18 The next model MUST be tried only when `failover` is true, no non-empty chunk was received in the attempt (content hidden by SDD-87 included), and the attempt failed with a rate limit (after EXEC-19 applies), HTTP 5xx, a timeout, an unreachable provider or a stream failure. Every other outcome MUST end the request: `auth`, `model_unavailable` (also when the status was 429 or 5xx, PROV-28), other HTTP errors, a stop at the output limit, `interrupted`, success, and any failure after text was received.
- EXEC-19 When `failover` is true and a model's first attempt fails with a rate limit whose wait is readable and at most `maxWaitSeconds`, MUST show `rate limited: waiting <n>s before retrying <model> (Ctrl+C to cancel)`, wait that long, then make one more attempt on the same model. `<n>` is the wait in seconds, rounded up. With `maxWaitSeconds` 0, or a wait that is missing, unreadable or longer, MUST NOT wait or retry that model. The wait here, in the maximum, the message and the delay, is what is left of it once the time since the response headers arrived is taken off (0 when past). The second attempt never waits again; its failure is handled by EXEC-18. The wait MUST use an injectable clock.
- EXEC-20 Ctrl+C during a wait MUST end it at once with the `interrupted` outcome (EXEC-3) and no further call. A wait is not an attempt and adds no history record. Ctrl+C during an attempt stops that attempt and the whole request.
- EXEC-21 Before the first attempt on the next model, after the failed attempt's error (EXEC-4), MUST show `switching to <next model>: <failed model> failed: <reason>`, `<reason>` being that error's reason, redacted (EXEC-9).
- EXEC-22 When every model of a list of two or more has failed in a way EXEC-18 passes on, MUST show `all models failed:` then one line `<model>: <reason>` per model, in order, with the reason of its last attempt. A list of one model shows only its error.
- EXEC-23 The request's outcome for the caller (answer text, status, usage, typed values) MUST be that of the last attempt, or `interrupted` after a cancelled wait. Text from two attempts MUST NOT be joined. EXEC-5 names the model that answered.
- EXEC-24 The wait and failover behavior MUST NOT depend on the provider or model.

- AC9 (EXEC-19, EXEC-16): fake clock, 429 with wait 5s then success: the wait is shown, two calls to the same model, two history records.
- AC10 (EXEC-19, EXEC-18): 429 with wait 5s, then 429 again: the second model is called; no second wait.
- AC11 (EXEC-19): 429 with wait 31s (default maximum), with no wait value, or with `maxWaitSeconds` 0: no wait, the second model is called.
- AC12 (EXEC-18, EXEC-21): HTTP 500, a timeout, a refused connection and a stream that fails, each before any text: the second model is called and the switch is shown.
- AC13 (EXEC-18): a stream failure after one chunk, HTTP 401, HTTP 404, a stop at the output limit and a cancel: no second model is called.
- AC14 (EXEC-22): both models return HTTP 500: the output names each with its reason.
- AC15 (EXEC-20): Ctrl+C during the wait: no further call, one history record, outcome `interrupted`.
- AC16 (EXEC-15): `failover` absent or false, two models, first returns 429 with wait 5s: one call to the first, same output as before.

### Rate-limit values for `/usage` (issue #66, D-073)

- EXEC-25 After each attempt, EXEC MUST pass to the usage service, through an interface it defines, the model id, the time its response headers arrived (the time it ended when none did), whether it succeeded, the EXEC-17 rate-limit value and wait, and the PROV-47 values. This MUST NOT change the outcome, the output, the history record, or the wait and failover behavior, and applies with or without `failover` and to SDD runs.

- AC17 (EXEC-25, EXEC-15): `failover` absent, a fake 429 with wait 40s: the usage service receives the model, the rate limit and 40s; the output and the history record are the same as before.
- AC18 (EXEC-25): with `failover: true`, a 429 on the first model and a success on the second give one report for each, under its own model id.
- AC19 (EXEC-25): an adapter reports headers, then 1 minute passes and the request fails or is cancelled: the usage service receives the reported values and the time of the headers.
- AC20 (EXEC-19): fake clock and the default maximum: a 429 with wait 40s whose body takes 15s waits 25s; wait 5s with a 1 minute body waits 0s; wait 40s with a 5s body does not wait.

### Concurrent model runs (issue #68, D-075)

- EXEC-26 Several model runs MAY be in progress at once (ARCH-14). Each keeps its own attempts, waits, output, history records, typed values and EXEC-25 reports. The end or failure of one MUST NOT stop, delay or change another. An adapter's `cancel()` may stop all of that provider's requests, so it MUST be used only when every run in progress is being cancelled (Ctrl+C).
- EXEC-27 The SDD caller MAY give a model run its ROUTE-15 list starting further down (SDD-191); EXEC-16, EXEC-21 and EXEC-22 then follow the order given. It MAY also give a check that EXEC asks before each attempt after the first, after any wait; when the check says no, the run makes no further call, shows no switch line and ends with the last attempt's outcome. Without them nothing changes.

- AC21 (EXEC-26): two fake runs on the same provider at once, one fails with HTTP 500: the other completes with its own text, usage and history record; `go test -race` passes.
- AC22 (EXEC-27): list `b`, `a` with `b` failing calls `a` next; a check that says no after the first failure gives one call, one history record and no switch line.
