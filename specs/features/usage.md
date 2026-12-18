---
id: USAGE
status: implemented
version: V2
depends_on: [CFG, ROUTE, EXEC, HIST, PROV]
modules: [internal/app/usage, internal/app/execution, internal/app/configuration, internal/infra/providers, internal/domain, internal/cli, cmd/agent-factory]
---
# Usage

Goal: show, without calling a model, how much of each configured model's quota the user has used, what the provider last said remains, and whether the model is rate limited now (issue #66, D-073).

## Rules

### Command

- USAGE-1 `/usage` MUST show the table of USAGE-3 from the active configuration, local history and the values in memory (USAGE-13). It MUST NOT send any request to a provider.
- USAGE-2 `/usage` with any argument MUST be refused with `usage: /usage` and show no table.

### Rows

- USAGE-3 The output MUST be a table with the columns `model`, `your use`, `limit`, `remaining`, `status`, in that order.
- USAGE-4 MUST show every model of `models.json`, in file order, including models that no routing command uses. With no configured model, MUST show `no models configured` instead of the table.
- USAGE-5 A model MUST have one row per entry of its `limits` (CFG-16), in file order, each with the model id and status. A model with no `limits` MUST have one row: tokens over the last hour, with `limit` `not set`.
- USAGE-6 After the model rows, each provider `limits` entry MUST have one row named `<provider> (all models)`, providers sorted by name and entries in file order. Its use is the sum over the provider's configured models; its `remaining` is `unknown` and its `status` is `-`. A provider limit MUST NOT fill the `limit` of a model row.

### Your use

- USAGE-7 Use MUST be computed only from history entries (HIST-1) whose `model` is the row's model id. The window is sliding: an entry counts when its timestamp is later than now minus the window and not later than now. "Now" MUST come from an injectable clock.
- USAGE-8 For unit `requests`, each entry in the window counts as one, whatever its status. For unit `tokens`, the use is the sum of the known input and output token counts.
- USAGE-9 When entries in the window have a null input or output count, a `tokens` cell MUST end with ` (+<n> calls without full token counts)`, `<n>` being the number of those entries (`1 call` for one). When no entry in the window has any known count, the number MUST be `unknown`. With no entry in the window, the use is `0 tokens`.
- USAGE-10 A use cell MUST be `<number> <unit> / <window>`. The window uses the largest of `d`, `h`, `m`, `s` that gives a whole number: 3600 is `1h`, 90 is `90s`.
- USAGE-11 Token and request counts (use, limit, remaining) below 1000 MUST be shown exactly; larger ones in `k` or `M`, rounded down to at most one decimal, without a trailing `.0`. Seconds and ages are not shortened.
- USAGE-12 Skipped history lines MUST give the HIST-10 warnings. Entries whose timestamp cannot be read MUST be left out with one warning giving their number. If history cannot be read, every use cell MUST be `unknown` alone, without unit or window, with a warning, and the rest of the table is still shown.

### Remaining and status

- USAGE-13 The last rate-limit values of each model (EXEC-25) MUST be kept in memory only, and MUST be cleared by a successful `/refresh`, since the key or provider may have changed. A failed `/refresh` keeps them.
- USAGE-14 `remaining` MUST be the last remaining value the provider reported for the model and the row's unit, shown as `<remaining> of <provider limit> (<age> ago)`, or `<remaining> (<age> ago)` when the provider gave no limit. Without a reported value it MUST be `unknown`. The age counts from when the response headers arrived (EXEC-25), in whole seconds, minutes, hours or days, rounded down, in the largest unit that is at least 1 (`0s` at first).
- USAGE-15 When at least one `remaining` value is shown, MUST add this line under the table: `remaining: last reported by the provider; its time window may differ from yours`.
- USAGE-16 The difference between a declared limit and the user's use MUST NOT be shown, as `remaining` or otherwise: a key can be shared.
- USAGE-17 `status` MUST be one of the following, from the last attempt that succeeded or was rate limited (HTTP 429, EXEC-17) since startup or the last successful `/refresh`. Any other outcome leaves it unchanged.

  | Last such attempt | Status |
  |---|---|
  | none | `unknown` |
  | success | `ok` |
  | rate limited with a wait that has not passed | `limited, retry in <n>s` (`<n>` rounded up) |
  | rate limited with a wait that has passed | `ok` |
  | rate limited with no readable wait | `limited <age> ago, retry time unknown` (age as USAGE-14) |

  The wait is counted from when the 429 was received.

### Limits of the feature

- USAGE-18 Declared limits, use, remaining and status MUST NOT block, delay, reorder or reroute a request.
- USAGE-19 Behavior MUST NOT depend on a specific provider or model name. Cost (EXEC-6) and API keys (SEC-1) MUST NOT be shown.

## Clarifications

- Illustrative output:

  ```
  model                    your use                                                   limit    remaining              status
  provider-a/model-x       120k tokens / 1h (+2 calls without full token counts)      1M       unknown                ok
  provider-a/model-x       8 requests / 1m                                            60       49 of 60 (12s ago)     ok
  provider-b/model-z       15k tokens / 1h                                            not set  unknown                unknown
  provider-a (all models)  23 requests / 1d                                           500      unknown                -
  remaining: last reported by the provider; its time window may differ from yours
  ```

- "Your use" covers only what `history.jsonl` still holds: deleted entries (HIST-6) and calls made with other tools are not counted. A request still running is not counted until its record is written (EXEC-8). Each attempt is one call (HIST-14).

## Out of scope

- A configurable usage endpoint per provider (issue #67).
- Letting failover skip a model known to be limited (EXEC-18 is unchanged).
- Alerts, live refresh of the table, saving status or remaining to disk.
- Reading the window or reset time of rate-limit headers.

## Acceptance criteria

All use a fixed clock, fake history and fake providers (TEST-2).

- AC1 (USAGE-7, USAGE-8): now is 12:00:00 and a model has the entries 10:59:59, 11:00:00, 11:00:01 and 12:00:01, each 10 input and 5 output tokens. With a 3600s `tokens` limit the use is `15 tokens / 1h`.
- AC2 (USAGE-5, USAGE-8): a model with the limits 1000000 tokens / 3600s and 60 requests / 60s has two rows, with limits `1M` and `60`; an `error` entry 10s old counts in the request row. A model without `limits` has one `tokens / 1h` row with `not set`.
- AC3 (USAGE-9): entries 10/5, null/null and 7/null give `22 tokens / 1h (+2 calls without full token counts)`; only one null/null entry gives `unknown tokens / 1h (+1 call without full token counts)`; no entry gives `0 tokens / 1h`.
- AC4 (USAGE-17): after a fake 429 with `Retry-After: 40` the status is `limited, retry in 40s`; 39.5s later `limited, retry in 1s`; 40s later `ok`.
- AC5 (USAGE-17): a model never called shows `unknown`; after a success `ok`; after a later timeout still `ok`. A 429 with no `Retry-After`, 5m ago, shows `limited 5m ago, retry time unknown`; a success then gives `ok`.
- AC6 (USAGE-14, USAGE-15): a fake provider reports requests limit 60 and remaining 49; 12s later a request row shows `49 of 60 (12s ago)` and the USAGE-15 line is present. With no limit header it shows `49 (12s ago)`. Without headers it shows `unknown` and the line is absent.
- AC7 (USAGE-16): with use 15 and a declared limit of 60 requests and no headers, the output contains no `45`.
- AC8 (USAGE-6): a provider with a 500 requests / 86400s limit and two models with 3 and 4 entries has the row `provider-a (all models)`, `7 requests / 1d`, `500`, `unknown`, `-`; its models without `limits` still show `not set`.
- AC9 (USAGE-1): `/usage` with fake adapters makes no execution or metadata call.
- AC10 (USAGE-2, USAGE-4): `/usage all` shows `usage: /usage` and no table; no configured model shows `no models configured`; a model no command uses is listed.
- AC11 (USAGE-10, USAGE-11): 999 shows `999`, 1000 `1k`, 1250 `1.2k`, 999999 `999.9k`, 1000000 `1M`; windows 60, 90 and 86400 show `1m`, `90s` and `1d`.
- AC12 (USAGE-12): a corrupted line and an entry with timestamp `soon` each give a warning and the other entries count; a history read error gives `unknown` use, a warning, and the limits and status are still shown.
- AC13 (USAGE-13): after a 429, a failed `/refresh` keeps the limited status; a successful one gives `unknown`.
- AC14 (USAGE-18): with use above a declared limit and a limited status, `/code hi` still calls the first listed model at once.
- AC15 (USAGE-19): with the key `sk-test-SECRET`, the output contains neither the key nor a cost.

## Open questions

None (D-073).
