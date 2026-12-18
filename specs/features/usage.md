---
id: USAGE
status: implemented
version: V2
depends_on: [CFG, ROUTE, EXEC, HIST, PROV]
modules: [internal/app/usage, internal/app/execution, internal/app/configuration, internal/infra/providers, internal/domain, internal/cli, cmd/agent-factory]
---
# Usage

Goal: show, without calling a model, how much of each configured model's quota the user has used, what the provider last said remains, and whether the model is rate limited now (issue #66, D-073). When the user configures a usage endpoint for a provider, also show what that endpoint reports (issue #67, D-074).

## Rules

### Command

- USAGE-1 `/usage` MUST show the table of USAGE-3 from the active configuration, local history and the values in memory (USAGE-13). It MUST NOT send any request to a provider, except the usage endpoint calls of USAGE-20 (D-074).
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

### Usage endpoints (issue #67, D-074)

- USAGE-20 `/usage` MUST call the usage endpoint (PROV-48) of every provider that has a `usage` block (CFG-17) and at least one configured model, once each and at the same time. Nothing else MUST call a usage endpoint: not startup, `/refresh`, a routed request or an `/sdd` run. A refused `/usage` (USAGE-2) calls none.
- USAGE-21 The output MUST be shown once, after every call has ended or been cancelled: first the USAGE-3 table, with the USAGE-15 line when it applies, then the endpoint table (USAGE-22). Use, ages, statuses and reset times MUST be computed at that moment. With no endpoint to call, the output MUST be the same as without this section.
- USAGE-22 Endpoint values MUST be shown only in their own table, never in a cell of the USAGE-3 table. It follows the line `reported by the usage endpoints set in models.json:` and has the columns `provider`, `model`, `window`, `unit`, `used`, `limit`, `remaining`, `resets`, in that order. With no row to show, the line and the table MUST be absent.
- USAGE-23 Rows MUST be ordered by provider name, then by mapping in file order, then by item in the order of the response, then `tokens` before `requests`. An item has one row for each unit that its mapping maps at least one count field for (CFG-19), even when every value is `unknown`.
- USAGE-24 The `model` cell MUST be:

  | Mapping and item | `model` cell |
  |---|---|
  | no `model` field mapped | `(all models)` |
  | a value equal to the exact API name (PROV-8) of a configured model of this provider | that model's id; with several such models, the rows are repeated for each, in file order |
  | any other text | no row; the item counts in the USAGE-28 line |
  | missing, or not text | `unknown` |

- USAGE-25 The `window` cell MUST be the mapping's `window`, or `unknown` when it has none. `used`, `limit` and `remaining` MUST be the mapped values, shortened as USAGE-11.
- USAGE-26 `resets` MUST be `in <duration>`, with the duration written as an age (USAGE-14), or `passed` when the time is not later than now.
- USAGE-27 A field that is not mapped, is missing from the item, or is `null` MUST show `unknown`, with no warning. A value of the wrong type (PROV-52) MUST show `unknown`, with one warning per mapping and field: `usage endpoint of "<provider>": mappings[<i>].fields.<field> has an unusable value in <n> items, shown as unknown` (`1 item` for one).
- USAGE-28 At most 100 rows MUST be shown per provider, followed, below the table, by `"<provider>": <n> more rows not shown` when there are more. Items of USAGE-24 that match no configured model MUST give the line `"<provider>": <n> items for models not in models.json not shown` (`1 item` for one).
- USAGE-29 A value MUST NOT be computed from other values: `remaining` is never `limit` minus `used`, and `used` is never `limit` minus `remaining` (as USAGE-16).
- USAGE-30 When a call fails (PROV-51), MUST show the warning `usage endpoint of "<provider>" failed: <reason>` and no endpoint row for that provider. The USAGE-3 table and the rows of the other providers MUST still be shown.
- USAGE-31 When the user cancels (TUI-91), the calls still running MUST stop, each with the warning `usage endpoint of "<provider>" cancelled`. The output MUST then be shown as USAGE-21, with the endpoints that had already answered.
- USAGE-32 Text from a response body MUST NOT appear in the output or in a warning: only numbers, times and configured names are shown. With SEC-1, this covers an endpoint that echoes the key.
- USAGE-33 A usage endpoint call MUST NOT add a history entry, and its result, HTTP 429 included, MUST NOT change the `remaining` (USAGE-14) or `status` (USAGE-17) cells. Its values MUST NOT be kept after the output is shown, and USAGE-18 applies to them.

## Clarifications

- Illustrative endpoint table, below the USAGE-3 table:

  ```
  reported by the usage endpoints set in models.json:
  provider    model               window   unit      used   limit  remaining  resets
  provider-a  provider-a/model-x  1d       tokens    1.2M   5M     unknown    in 7h
  provider-a  provider-a/model-x  1d       requests  230    1k     unknown    in 7h
  provider-b  (all models)        unknown  tokens    40k    500k   460k       unknown
  ```

- The endpoint values may include calls made with other tools or by other people using the same key, so they can differ from "your use".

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

- For usage endpoints: several endpoints per provider, a separate key or extra headers, methods other than `GET`, pagination, changing query values (such as today's date), list positions, filters, scripts or expressions in mappings, values derived from others, cost, saving or caching the values, and using them for routing or failover.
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
- AC9 (USAGE-1): `/usage` with fake adapters makes no execution, metadata or usage endpoint call when no provider has a `usage` block.
- AC10 (USAGE-2, USAGE-4): `/usage all` shows `usage: /usage` and no table; no configured model shows `no models configured`; a model no command uses is listed.
- AC11 (USAGE-10, USAGE-11): 999 shows `999`, 1000 `1k`, 1250 `1.2k`, 999999 `999.9k`, 1000000 `1M`; windows 60, 90 and 86400 show `1m`, `90s` and `1d`.
- AC12 (USAGE-12): a corrupted line and an entry with timestamp `soon` each give a warning and the other entries count; a history read error gives `unknown` use, a warning, and the limits and status are still shown.
- AC13 (USAGE-13): after a 429, a failed `/refresh` keeps the limited status; a successful one gives `unknown`.
- AC14 (USAGE-18): with use above a declared limit and a limited status, `/code hi` still calls the first listed model at once.
- AC15 (USAGE-19): with the key `sk-test-SECRET`, the output contains neither the key nor a cost.
- AC16 (USAGE-20, 22, 23, 25): provider `a` answers `{"data": [{"model_id": "x", "tokens": {"used": 1200000, "limit": 5000000}, "requests": {"used": 230, "limit": 1000}}]}`; provider `b` answers `{"quota": {"spent": 40000, "left": 460000}}`. With configuration only, the endpoint table has, in order: `a`, the id of model `x`, tokens `1.2M` of `5M`; the same model, requests `230` of `1k`; `b`, `(all models)`, tokens used `40k`, limit `unknown`, remaining `460k`. Each fake receives one request. The USAGE-3 table is the same as without `usage` blocks.
- AC17 (USAGE-20): startup, `/refresh`, `/code hi` and `/usage all` make no usage endpoint call; nor does `/usage` for a provider with a `usage` block and no configured model.
- AC18 (USAGE-27): an item with no `tokens.limit` shows limit `unknown` and no warning; `"used": "many"` in two items shows `unknown` twice and one warning `usage endpoint of "a": mappings[0].fields.tokensUsed has an unusable value in 2 items, shown as unknown`.
- AC19 (USAGE-24, USAGE-28): for a configured model with id `or/s` and API name `s-5`, the item `s-5` gives a row `or/s`; the items `other-1` and `other-2` give no row and the line `"a": 2 items for models not in models.json not shown`; an item with no model value gives a row `unknown`.
- AC20 (USAGE-28): 130 items with no `model` mapped and only token fields give 100 rows and `"a": 30 more rows not shown`.
- AC21 (USAGE-26): now is 12:00:00Z; a reset at 14:59:00Z shows `in 2h`, one at 12:00:00Z shows `passed`.
- AC22 (USAGE-29): used 10 and limit 60 with no remaining mapped shows remaining `unknown`, and no cell is `50`.
- AC23 (USAGE-30): for each of HTTP 401, 404 and 500, invalid JSON, a body over the limit and a timeout, provider `a` gives one warning starting with `usage endpoint of "a" failed: `, the USAGE-3 table is complete, and the rows of provider `b` are shown.
- AC24 (USAGE-31): `b` has answered and `a` stalls; on cancel, the fake of `a` sees its request cancelled, and the output has the USAGE-3 table, the rows of `b` and `usage endpoint of "a" cancelled`.
- AC25 (USAGE-32): with the key `sk-test-SECRET`, an endpoint that returns it as the model name, as a count, as the reset time, and in the body of a 401 and of invalid JSON: the output never contains `sk-test-SECRET`.
- AC26 (USAGE-33, USAGE-13): after a successful `/code hi`, a usage endpoint answering 429 leaves the model's status `ok` and its `remaining` unchanged, and history has one entry. A second `/usage` calls the endpoint again.
- AC27 (USAGE-21): with a fake clock, an endpoint that answers after 5s: a status that was `limited, retry in 40s` when `/usage` was submitted shows `limited, retry in 35s`.

## Open questions

None (D-073, D-074).
