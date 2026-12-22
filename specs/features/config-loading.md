---
id: CFG
status: implemented
version: V1
depends_on: []
modules: [internal/app/configuration, internal/infra/storage]
---
# Config loading

Goal: locate, check, and validate the user's files at startup without ever modifying them.

## Rules

- CFG-1 MUST resolve the directory as `$AGENT_FACTORY_HOME` if set, else `~/.agent-factory/` (D-001, D-007).
- CFG-2 MUST check that `models.json`, `strategies.json`, `models-metadata.json` exist at startup and show one warning per missing file, naming its full expected path.
- CFG-3 Missing `models.json`: warn that no model is usable and explain how to create it. MUST NOT crash. MUST NOT create it.
- CFG-4 Missing `strategies.json`: warn that routing commands are unavailable and point to `/suggest` then `/refresh`. MUST NOT crash. MUST NOT create it.
- CFG-5 MUST validate `models.json` and `strategies.json` (typed structs, unknown fields rejected, explicit `Validate()`; CONV-5). On invalid content, show file, field path, and reason. MUST NOT crash.
- CFG-6 MUST NOT write `models.json` or `strategies.json` (ARCH-7).
- CFG-7 MUST show a configuration summary (providers, models, enabled commands, strategy). API keys MUST NOT appear in it (SEC-1).
- CFG-8 SHOULD warn when `models.json` permissions are broader than owner-only (D-006).
- CFG-9 Missing metadata fields on a model MUST NOT make the model invalid.
- CFG-10 If an enabled `strategies.json` assignment names a model absent from `models.json`, that command MUST be unusable and a warning MUST be shown. Other commands stay usable.

## Clarifications

- CFG-5 checks: `models.json` rejects empty or duplicate model ids and models naming an undeclared provider; `strategies.json` requires `strategy` in `cost|speed|capability`, command keys in `/fast|/code|/reason|/creative`, no empty model id, and no model twice in one command (CFG-14, D-072, which partly reverses D-004). Provider and model entry fields added by PROV (`type`, `baseUrl`, `timeoutSeconds`, `model`, `maxOutputTokens`) are validated as PROV-1..9 state.
- CFG-5 also covers a file that exists but cannot be read: reported as a problem (path `$`), never a crash. Only context cancellation returns an error.
- CFG-8 warns when any group or other permission bit is set.
- CFG-10: one unknown model in an assignment makes that command unusable.
- A missing `models-metadata.json` gets a warning (CFG-2) saying it is generated at startup.

## Out of scope

Editing config from the CLI. Creating template files. Watching files for changes (that is `/refresh`).

## Acceptance criteria

- AC1 (CFG-2,3,4): empty home dir shows three warnings with paths; app still starts.
- AC2 (CFG-5): malformed JSON and schema violations produce an error naming file and field.
- AC3 (CFG-6): after any startup, `models.json` and `strategies.json` are byte-identical.
- AC4 (CFG-7): summary output contains no API key text.
- AC5 (CFG-9): a model with no metadata loads.
- AC6 (CFG-10): a command naming an unknown model is marked unusable with a warning; other commands still work.

## Open questions

None.

## V2 amendments (implemented with SDD; D-041)

These apply with SDD (V2). The V1 rules above stay unchanged for V1. New IDs never reuse old ones.

- CFG-11 MUST validate the optional `sdd` object (FILE-4): only the six subcommand keys, each value one of `/fast|/code|/reason|/creative`, otherwise a CFG-5 error naming file and field. An absent `sdd` object is valid and means defaults (SDD-37). A mapped command that is disabled or unassigned is NOT a configuration error; it is refused at run time (SDD-38).

- AC7 (CFG-11): `"sdd": {"review": "/fast"}` loads; `"sdd": {"deploy": "/code"}` and `"sdd": {"spec": "/nope"}` each give an error naming file and field; no `sdd` object loads.
- CFG-12 The `sdd` object also accepts the keys `plan` and `spec-staged` (amends CFG-11, D-069).
- AC8 (CFG-12): `"sdd": {"plan": "/fast", "spec-staged": "/reason"}` loads.
- CFG-13 A command in `strategies.json` MAY have `failover` (boolean, default `false`) and `maxWaitSeconds` (integer from 0 to 300, default 30; 0 means never wait). Any other type or value MUST be a CFG-5 error naming the file and the field. `maxWaitSeconds` is used only when `failover` is true (EXEC-19).
- CFG-14 A command MAY list several models. The same model id twice in one list MUST be a CFG-5 error naming the file and the field. The order is the user's; the tool MUST NOT add or reorder models. CFG-10 applies to every listed model, with or without `failover`.

- AC9 (CFG-13): `"failover": "yes"`, `"maxWaitSeconds": 301`, `-1` and `1.5` each give an error naming `strategies.json` and the field; a command with neither field loads.
- AC10 (CFG-14, CFG-10): `["p/x", "p/y"]` loads; `["p/x", "p/x"]` gives an error naming `commands./code.models`; `["p/x", "p/unknown"]` makes the command unusable with a warning.
- CFG-15 In the CFG-7 summary, a command with `failover` MUST be followed by `(failover)`. A command without it that lists several models MUST show the first, then `(not used without failover: <the others>)`.

- AC11 (CFG-15): `["a", "b"]` shows `/code -> a (not used without failover: b)`; with `failover: true`, `/code -> a, b (failover)`; one model and no `failover` shows `/code -> a`.

### Declared limits (issue #66, D-073)

- CFG-16 A model entry and a provider entry in `models.json` MAY have `limits`: a list of objects, each with exactly `unit` (`tokens` or `requests`), `max` (integer of at least 1) and `windowSeconds` (integer from 1 to 31536000), all required. An absent, `null` or empty list means no declared limit. Any other type or value, or two entries of one list with the same `unit` and `windowSeconds`, MUST be a CFG-5 error naming the file and the field. Limits are for display only (USAGE-18).

- AC12 (CFG-16): `"limits": [{"unit": "tokens", "max": 1000000, "windowSeconds": 3600}, {"unit": "requests", "max": 60, "windowSeconds": 60}]` loads on a model and on a provider. On the first model, `"unit": "words"` gives an error naming `models.json` and `models[0].limits[0].unit`; `"max": 0`, `"max": 1.5`, a missing `windowSeconds` and a repeated unit and window each give an error naming the file and the field. On provider `p`, the path starts with `providers.p.limits`.

### Usage endpoint (issue #67, D-074)

- CFG-17 A provider entry in `models.json` MAY have `usage`: an object with exactly `path` (CFG-18) and `mappings` (CFG-19), both required. Absent or `null` means no usage endpoint. Every violation of CFG-17..20 MUST be a CFG-5 error naming the file and the field.
- CFG-18 `path` MUST be text that starts with a single `/` and is a valid URL path with an optional fixed query. A scheme, a host (an absolute URL or a leading `//`), a fragment, a backslash, a space or a control character MUST be refused.
- CFG-19 `mappings` MUST be a list of 1 to 20 objects. Each has `fields` (required) and MAY have `window` and `items`:
  - `window`: text of 1 to 30 printable characters, shown as written, for example `1d` or `month`.
  - `items`: the dotted path of a list in the response.
  - `fields`: an object whose keys are among `model`, `tokensUsed`, `tokensLimit`, `tokensRemaining`, `requestsUsed`, `requestsLimit`, `requestsRemaining` and `resetAt`, and whose values are dotted paths. At least one of the six count fields (`tokens...` or `requests...`) MUST be present.
- CFG-20 A dotted path MUST be one or more non-empty names separated by `.`. Each name is an exact, case-sensitive JSON object key. There is no syntax for list positions, wildcards, escapes or expressions.
- CFG-21 When the entry's `apiKey` has 8 characters or more, a `path`, `window`, `items` or `fields` value that contains it, as written or percent-encoded, MUST be a CFG-5 error that names the field and does not show the value (SEC-1, PROV-19).

- AC13 (CFG-17, CFG-19): the FILE-9 example loads. On provider `p`, a missing `path` gives an error naming `models.json` and `providers.p.usage.path`; an empty `mappings`, an unknown key `method`, `fields` with only `model` and `resetAt`, an unknown field `cost` and a 31-character `window` each give an error naming the file and the field.
- AC14 (CFG-18): `/v1/usage` and `/v1/usage?period=day` load; `https://other.example/usage`, `//other.example/usage`, `v1/usage`, `/v1/usage#x`, `/\\other.example` (JSON) and the empty text are refused.
- AC15 (CFG-20): `tokens.used` loads; the empty text, `tokens..used`, `.used` and `used.` are refused.
- AC16 (CFG-21): with `apiKey` `sk-test-SECRET`, the path `/usage?key=sk-test-SECRET` gives an error naming `providers.p.usage.path` that does not contain `sk-test-SECRET`. With `apiKey` `x`, the path `/x/usage` loads.

### Parallel parts (issue #68, D-075)

- CFG-22 `strategies.json` MAY have a top-level `sddMaxParallel`, next to the `sdd` object: an integer from 1 to 3, default 1. Any other type or value, `null` included, MUST be a CFG-5 error naming the file and the field. It is valid with or without an `sdd` object, is read again on `/refresh`, and adds nothing to the CFG-7 summary. Its effect is SDD-188.

- AC17 (CFG-22): `1`, `2`, `3` and no field load; `0`, `4`, `-1`, `1.5`, `"2"`, `true` and `null` each give an error naming `strategies.json` and `sddMaxParallel`; `sdd.sddMaxParallel` is rejected as an unknown field.
