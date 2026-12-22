# Roadmap

Only the current version is buildable. Everything else needs a product decision first (add it to `decisions.md`).

## V1 (released as `v1.0.0`)

Interactive Linux TUI that routes each request to exactly one configured model via an explicit routing command. Features: CFG, META, STRAT, ROUTE, EXEC, HIST, REFRESH, TUI, PROV. PROV (built-in Anthropic, OpenAI-compatible and Ollama adapters) is the V1 release gate.

## Not in V1 (do not build)

- GUI, hosted backend, accounts, central service, telemetry.
- Tool writing or editing `models.json` or `strategies.json`.
- Automatic model discovery or task classification.
- Default model or implicit routing.
- Custom or renamed routing commands.
- Multi-model collaboration, orchestration, agent teams.
- Conversation history or multi-turn context.
- Automatic fallback or retry to another model.
- Actual cost tracking or display.
- Usage-based learning or automatic strategy adaptation.
- Database for history.
- Encryption at rest for API keys.

## V2 (current)

The SDD spec is `implemented`, including partial runs (D-044, D-045) and the result summary (SDD-81..92, D-052..D-055, D-057), and withdrawn and checkable rules (SDD-93..100, D-058). It also includes direct implement writes (SDD-101..112, TUI-77, D-059). Scope (D-042): SDD only, plus the TUI working indicator (D-047), input recall (D-049), wheel scrolling with a scroll hint (D-050) the input box state (D-051), the result summary (D-052) and the staged `spec-validate` with one retry per part (D-065).

- **SDD workflow** (SDD): `/sdd` scaffolds spec-driven development in the user's project (`init`) and drives it: `roadmap`, `spec`, `spec-validate`, `implement`, `spec-review`, `review`. Optional partial runs of `spec-validate` and `spec-review` (SDD-66..74, D-044, issue #19). The service tells the screen whether an approval answer calls a model (SDD-79, D-048). Each subcommand runs on its mapped model (D-034); file changes are written only after the user approves the diff (D-033, D-035), except `implement` (D-059).
- **Working indicator** (TUI-29..36, D-047, D-048, issue #16): animated `working... Ns` status line above the input box while a model run is in progress.
- **Input recall** (TUI-37..49, D-049, issue #15): Up/Down recall previously submitted lines, kept in memory only.
- **Wheel scrolling and scroll hint** (TUI-50..60, D-050, issue #17): the mouse wheel scrolls the output area and the status line says how to scroll; `AGENT_FACTORY_NO_MOUSE=1` turns mouse capture off.
- **Input box state** (TUI-61..73, SDD-80, D-051, issue #18): the input prompt says whether a run is active or an answer is expected, and a line refused by routing during a run says so.
- **Result summary** (SDD-81..92, TUI-74..76, D-052, issue #24): after `spec-validate`, `spec-review` and `review`, a summary with the verdict, the numbered problems and the proposed files sits just above the approval prompt; file contents are hidden while streaming and shown only in the diff.
- **Withdrawn and checkable rules** (SDD-93..100, D-058, issue #25): a removed rule keeps its line as `- <ID>-<n> (withdrawn) <reason>` and is never reused; reviews, validation and implement skip it; `spec-validate` asks whether each rule can be checked from the feature's `modules`.
- **Direct implement writes** (SDD-101..112, TUI-77, D-059, issue #32): `/sdd implement` writes its files with no approval prompt, refuses when files under `modules` have uncommitted changes, and ends with a report of the written files with line counts and the next steps (tests, `git diff`, `/sdd spec-review`).
- **Next step and readable results** (SDD-113..126, TUI-78..81, D-060, issue #26): every `/sdd` run ends with `next: <command>`; rejections say what happened and that nothing was written; dependency problems are listed apart and never returned as files; approvals show a short file list with line counts, `show` prints the full diff, and `open` or `/sdd last` opens the last result in `$VISUAL`/`$EDITOR`. In memory only, no extra model call.
- **Decision entries appended by the tool** (SDD-127..135, D-061, issue #27): `roadmap` and `spec <id>` return only new decision entries; the tool assigns the `D-0NN` id and the local date and appends them, so existing lines cannot change.
- **Partial results kept after the status write** (SDD-136..140, D-062, issue #45): the status line is left out of the fingerprint, so `status` still shows the passed results after `yes`, with a `(status is now ...)` note; a partial pass proposes only forward status moves. Follow-ups (SDD-141..143, D-063): `yes` writes nothing when a target file changed since the proposal was built; rule ids of any feature id are checked in `## Rules`, and `review` matches changes from a project dir inside a larger repository.
- **Corrected spec keeps every rule** (SDD-144..145, D-064, issue #53): the corrected spec of a failed `spec-validate` is rejected whole when it drops a rule or reactivates a withdrawn one, as for `spec <id>`; the whole `spec-validate` instruction says so.
- **Staged spec-validate** (SDD-146..158, EXEC-13, TUI-83, D-065, issue #50): `/sdd spec-validate <id> auto` runs the three parts in one command and retries a part once, on the same model, after a stream failure or a timeout. `/sdd review` also matches the old path of a renamed file (D-066, issue #54). Audit follow-ups (SDD-159, D-067): a passing `spec-validate` keeps `implemented`, and `init`, `review` and `last` take no argument.
- **Output-limit stops** (PROV-39..45, EXEC-13, D-068, issue #51): an answer cut off by the output token limit ends as a non-retryable `provider_failure` instead of a success, so `implement` writes nothing; an `openai` stream with `finish_reason: "stop"` and a clean close succeeds without `[DONE]`.

- **Requests too big for the model** (SDD-160..178, EXEC-14, TUI-84, CFG-12, D-069, issue #58): a hint after a failed `spec` or `roadmap`, `/sdd plan` to split a request, and `/sdd spec-staged` to write a spec in short calls.
- **Better `/sdd plan` split** (SDD-164..167 amended, SDD-179..183, D-070, issue #64): concrete split limits, `modules` per feature, optional `into <N>`, a notice for a single-feature answer to a multi-action request, and short `/sdd spec` commands. Audit fixes (D-071): bare patches are rejected, `/sdd last` follows staged calls, and the suggested `plan` command keeps a trailing `into <N>` as text.
- **Limited wait and opt-in failover** (ROUTE-15, EXEC-15..24, CFG-13..15, PROV-46, HIST-14, SDD-184..187, TUI-85..86, D-072, issue #65): with `failover: true` on a routing command, a short wait and one retry on HTTP 429, then the next listed model.
- **Usage and limit status** (USAGE, CFG-16, ROUTE-16, EXEC-25, PROV-47, TUI-87..89, D-073, issue #66): `/usage` shows, per configured model, the user's own use from history against optional declared limits, what the provider last reported as remaining, and the rate-limit status. Display only, no model call, no cost.
- **Usage endpoints** (USAGE-20..33, CFG-17..21, PROV-48..53, TUI-90..93, D-074, issue #67): an optional `usage` block on a provider in `models.json` tells `/usage` which URL of the same host to read and how to map its JSON. The values are shown in their own table. Configuration only, no provider-specific code. While a `/refresh` runs, new model runs are refused (REFRESH-11).
- **Parallel parts in staged spec-validate** (SDD-188..198, CFG-22, D-075, issue #68): with `sddMaxParallel` 2 or 3 in `strategies.json`, the parts of `/sdd spec-validate <id> auto` run at the same time; with failover they are spread over the `models` list. Default 1 changes nothing.

Still out of V2: parallel model runs other than D-075, fallback or automatic retry other than the opt-in of D-072 and the one retry of SDD-150 (D-065), agentic tool-calling loops, running tests or other commands (except git for `/sdd review` and `/sdd implement` and the user's editor for `edit`, D-037, D-043, D-059), agent teams, free-form multi-turn chat, automatic strategy adaptation, writing `models.json`/`strategies.json`, GUI, hosted backend, telemetry, database, encryption at rest.

## Later candidates (unordered)

Default model, automatic task classification, cost tracking, usage-informed recommendations, agent teams, free-form conversation context, fallback and retry beyond D-072 and SDD-150, a staged `spec-review <id> auto`, parallel parts for other commands, agentic implement with test runs, `/sdd implement --review` to keep the approval prompt (D-059), tool-assisted strategy writing, optional sync.
