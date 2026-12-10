---
id: SDD
status: implemented
version: V2
depends_on: [CFG, ROUTE, EXEC, HIST, TUI]
modules: [internal/app/sdd, internal/cli, internal/infra/editor, internal/infra/gitcli, internal/infra/storage]
---
# SDD workflow

Goal: help users build their product with spec-driven development. Agent-factory scaffolds the SDD files in their project, then writes roadmaps and specs, validates specs, implements them, and reviews code. Each command runs on the right model, and every file change needs the user's approval (D-033), except `implement`, which writes directly within its allowed paths, with git as the safety net (SDD-101..112, D-059).

Rules SDD-1..29 (earlier pipeline design) are removed and their IDs are not reused (D-033).

## Rules

### Project and commands

- SDD-30 The project dir MUST be the current working directory at launch. All SDD paths are relative to it.
- SDD-31 Subcommands are `init`, `roadmap <input>`, `spec <input>`, `spec <id> <input>` (SDD-64), `spec-validate <id> [part|status]` (SDD-66), `implement <id>`, `spec-review <id> [rule-id ...|status]` (SDD-66), `review`. `/sdd` with no argument MUST list them and say whether the project is initialized. An unknown subcommand MUST be refused with that list.
- SDD-32 Every subcommand except `init` MUST be refused when `specs/index.md` does not exist, pointing to `/sdd init`.
- SDD-33 `<input>` MUST be read as a file when it is a single token naming an existing regular file (relative to the project dir or absolute; read-only, may be outside the project). Otherwise it is free text. Empty input MUST be refused.
- SDD-34 `<id>` MUST name a feature in `specs/index.md`. Unknown ids MUST be refused with the list of known ids.

### Init

- SDD-35 `/sdd init` MUST NOT call a model. It MUST create these files from built-in, language-neutral templates (derived from this repo's specs): `AGENTS.md`, `specs/index.md`, `specs/roadmap.md`, `specs/decisions.md`, `specs/common/project.md`, `specs/common/architecture.md`, `specs/common/conventions.md`, `specs/templates/feature.md`, `specs/templates/change.md`, `specs/templates/roadmap.md`, and an empty `specs/features/` dir.
- SDD-36 `/sdd init` MUST list the files it will create and the existing files it will skip, then ask for confirmation (TUI-19). MUST NOT overwrite any existing file.

### Models

- SDD-37 Each model-using subcommand MUST map to one routing command through the optional `sdd` object in `strategies.json` (D-034). Defaults: `implement` → `/code`; `roadmap`, `spec`, `spec-validate`, `spec-review`, `review` → `/reason`.
- SDD-38 The model MUST be resolved from the mapped command with ROUTE's rules (enabled, assigned, first model, CFG-10). If it does not resolve, MUST refuse with the subcommand, command and ROUTE-4 reason; nothing is executed.
- SDD-39 Each model run MUST be one EXEC call on exactly one model (ARCH-5), with EXEC's streaming, cancellation, error and usage behavior (EXEC-2..5). MUST NOT retry or fall back (EXEC-4).
- SDD-40 Only one SDD subcommand MAY run or wait for approval at a time. While one does, other `/sdd` subcommands and routing requests MUST be refused like TUI-14, and `/refresh`, `/history delete` and `/history clear` MUST be refused (REFRESH-10, TUI-27). Read-only tool commands still run (TUI-13).

### Context sent to the model

- SDD-41 Each subcommand MUST send a built-in instruction plus exactly this context, each part labeled with its path:
  - `roadmap`: `AGENTS.md`, `specs/common/project.md`, `specs/roadmap.md`, `specs/templates/roadmap.md`, `specs/decisions.md`, the input.
  - `spec`: `AGENTS.md`, `specs/index.md`, `specs/roadmap.md`, `specs/common/*.md`, `specs/templates/feature.md`, the input.
  - `spec-validate`: the feature file, its `depends_on` feature files, `specs/index.md`, `specs/roadmap.md`, `specs/decisions.md`, `specs/common/*.md`.
  - `implement` and `spec-review`: `AGENTS.md`, the feature file, its `depends_on` feature files, `specs/common/*.md`, and the source files under the feature's `modules` folders (SDD-42).
  - `review`: `AGENTS.md`, `specs/common/conventions.md`, the uncommitted diff (SDD-56), and the feature files whose `modules` contain a changed file.
- SDD-42 Source files (text files: a file with a NUL byte in its first 8000 bytes is binary) MUST be limited to the `modules` folders, MUST exclude `.git/`, binary files and git-ignored files (rules from the root `.gitignore`, `.git/info/exclude` and nested `.gitignore` files, read by the tool without running git, SDD-58; the global excludes file is not read), and MUST NOT include files outside the project dir.
- SDD-43 If the context exceeds the size cap (SDD-62), MUST refuse before calling the model, naming the largest contributing files.
- SDD-44 Normal routing requests stay independent (ROUTE-9, EXEC-7). Only SDD prompts carry file context.

### Proposals and approval

- SDD-45 A model's file changes MUST be returned in a fixed proposal format (full file content per path, SDD-61). Format: for each file `=== FILE: <path> ===`, the full content, then `=== END FILE ===`; a deletion request is `=== DELETE: <path> ===` (rejected, SDD-47). Text outside the blocks is ignored. If the output has no block, has an unclosed block, or cannot be parsed, MUST show it raw and write nothing.
- SDD-46 Each subcommand MAY only write its allowed paths: `roadmap` → `specs/roadmap.md`, `specs/decisions.md`; `spec` (new) → one new `specs/features/<name>.md`, `specs/index.md`; `spec <id>` (change) → that feature file, `specs/index.md`, `specs/decisions.md` (append only, SDD-64); `spec-validate` → the feature file, `specs/index.md`; `implement` → files under the feature's `modules` folders, tests included (SDD-65); `spec-review` → the feature file, `specs/index.md`; `review` → nothing. A proposal touching any other path, a path outside the project dir (after resolving `..` and symlinks), or `.git/` MUST be rejected whole, with the offending paths shown.
- SDD-47 MUST NOT delete files. A proposal requesting a deletion MUST be rejected whole.
- SDD-48 Before writing, MUST show each proposed file as new or changed, with a diff against its current content, then ask for approval. Not for `implement` (SDD-101).
- SDD-49 The approval answers are `yes`/`y` (write all files), `no`/`n` (discard), `redo [feedback]` (rerun the same subcommand with the previous proposal and the feedback added to the prompt), and `edit` (open the proposal in `$VISUAL`, else `$EDITOR`, then re-parse, re-check SDD-46 and ask again). Any other answer MUST show the valid answers and keep waiting. Ctrl+C at the prompt counts as `no`. Not for `implement`, which has no approval prompt, `redo` or `edit` (SDD-101).
- SDD-50 `edit` MUST use a temp file in the OS temp dir with owner-only permissions, deleted after the editor exits. With no editor variable set, it MUST say so and keep waiting. An empty save or a non-zero exit leaves the proposal unchanged.
- SDD-51 Approved files MUST be written atomically (FILE-2). If any write fails, MUST report which files were and were not written.

### Status lifecycle

- SDD-52 Feature statuses are `draft`, `ready`, `implemented`, kept in both the feature front matter and `specs/index.md`. Status edits MUST be made by the tool itself (not taken from model text) and included in the proposal (SDD-48). In `specs/index.md` only the target feature's row may change (or be added by `spec`, with its file matching the feature file); a proposal that changes, adds or removes any other row MUST be rejected whole.
- SDD-53 `spec` MUST create the feature with status `draft`, a unique id not already in the index, and a matching index row. A proposal with a duplicate id or invalid front matter MUST be rejected. Front matter is invalid when the `---` block is missing or `id` is missing or contains whitespace or `|`.
- SDD-54 The model's verdict for `spec-validate`, `spec-review` and `review` MUST be read from the last line of the model output of the form `VERDICT: pass` or `VERDICT: fail` (case-insensitive; the last non-empty line); a missing or unreadable marker counts as `fail`.
  - `spec-validate`: `pass` → propose status `ready`, changing only the status lines (the model's spec text is not written). `fail` → show the problems and propose a corrected spec that stays `draft`.
  - `spec-review`: `pass` → propose status `implemented`. `fail` → show the gaps, write nothing.
  - `review`: show the verdict and findings, write nothing.
- SDD-55 `implement` MUST be refused unless the feature's status is `ready`. On an `implemented` feature, the refusal MUST say to change the spec first (SDD-63, SDD-64).

### Review

- SDD-56 `review` MUST get the diff by running `git diff HEAD` directly (no shell) in the project dir, plus untracked files that are not ignored. It MUST NOT run any other command (the untracked listing is `git ls-files --others --exclude-standard`, ARCH-12). If the dir is not a git repo, or the repo has no commit yet, MUST refuse with a clear message and not call the model. With no changes, MUST say so and not call the model.

### History and safety

- SDD-57 Every model run MUST produce one HIST record (EXEC-8) with an extra field `sdd` holding the subcommand. No prompt, file or output text is stored (HIST-3).
- SDD-58 MUST NOT run any command except SDD-56's git call, SDD-108's `git status` for `implement`, and the user's editor for `edit` (SDD-50, started without a shell). MUST NOT commit, stage or touch git state.
- SDD-59 MUST NOT write `models.json` or `strategies.json` (ARCH-7; a proposal naming such a file is rejected before the approval prompt), or any file outside SDD-36/SDD-46 paths except `history.jsonl` and the SDD-50 temp file.
- SDD-60 Command handling, context building, proposal parsing, path checks and status edits MUST live in the application layer (ARCH-3). The editor and git calls MUST sit behind interfaces so tests use fakes (ARCH-8).

### Limits and spec changes (D-040)

- SDD-61 Proposals MUST contain full file content only; diffs or patches MUST NOT be accepted (rejected as unparsable, SDD-45). A file whose current content alone exceeds the size cap cannot be changed by `implement`; the refusal names it. The same refusal applies to `spec-review`, which sends the same source files.
- SDD-62 The size cap is 400 KB (400 × 1024 bytes) of text per prompt (instruction, context and input together, counting a small fixed overhead per labeled part). No per-model limit in V2.
- SDD-63 Re-implementing an `implemented` feature MUST NOT be possible directly; the spec is changed first (SDD-64), which resets it to `draft`, then validated again (`spec-validate`) to return to `ready`.
- SDD-64 `/sdd spec <id> <input>` MUST be treated as a change to an existing feature when the first token exactly matches (case-sensitive) an id in `specs/index.md` and input follows. It MUST send the feature file, its `depends_on` feature files, `specs/templates/change.md`, `specs/index.md`, `specs/decisions.md`, `specs/common/*.md` and the input. The proposal MUST keep the feature id and MUST NOT renumber or reuse rule IDs; a removed rule stays as a withdrawn rule (SDD-93..95); the tool MUST reset the status to `draft` in the front matter and the index (SDD-52). A `specs/decisions.md` change MUST only append lines; any other edit to it rejects the proposal whole.
- SDD-65 `implement` MUST NOT write tests or any file outside the feature's `modules` folders (SDD-46); tests live in those folders.

### Partial runs (D-044)

Optional smaller runs of `spec-validate` and `spec-review` for models or providers that cannot finish a whole run (for example `stream failed: ended early`). The whole run stays the default.

- SDD-66 `spec-validate <id>` MAY take one more token: a part (`rules`, `acceptance`, `consistency`) or `status`. `spec-review <id>` MAY take one or more rule ids of that feature, or `status` alone. With no extra token, both MUST behave exactly as SDD-54 (whole run).
- SDD-67 A feature's rule ids are the tokens of the form `<ID>-<number>` that start a list item (`- `) in the feature file's `## Rules` section, except withdrawn rules (SDD-93, SDD-96). An unknown part, a rule id not in that set, `status` mixed with other tokens, or more than one token after `spec-validate <id>` MUST be refused before any model call, listing the valid parts or the feature's rule ids.
- SDD-68 The parts check: `rules` — each rule is clear, testable, has a unique id and covers one behavior; `acceptance` — each rule has at least one concrete acceptance criterion; `consistency` — `depends_on`, `specs/index.md`, `specs/roadmap.md` and `specs/decisions.md` agree with the spec.
- SDD-69 A partial run MUST be one EXEC call on one model (SDD-39), resolved like the whole run (SDD-37, SDD-38), with the same context (SDD-41, SDD-43) and an instruction limited to the part or the listed rule ids. The instruction MUST ask for problems and the SDD-54 verdict marker only, and MUST NOT ask for a copy or corrected version of the spec. It produces one HIST record with `sdd` set to the subcommand (SDD-57).
- SDD-70 A partial run MUST NOT propose or write any file change, whether it passes or fails (except SDD-72). On `fail` it MUST show the problems or gaps.
- SDD-71 Partial results MUST be kept in memory only, per feature and subcommand, as pass/fail for each part or rule id, together with a fingerprint of the inputs: the feature file content for `spec-validate`; the feature file content and the SDD-42 source files for `spec-review`. A result whose fingerprint no longer matches the current files MUST count as not run. A run that ends with an EXEC error or is cancelled (EXEC-3, EXEC-4) MUST record nothing and leave other results unchanged; a completed run with no readable marker records `fail` (SDD-54).
- SDD-72 When a partial run leaves every part (`spec-validate`) or every rule id of the feature (`spec-review`) recorded as `pass` with a current fingerprint, the tool MUST propose the status change of a whole `pass` (`ready` or `implemented`, status lines only, SDD-52, SDD-54) for approval (SDD-48, SDD-49). A single partial pass alone MUST NOT change any status.
- SDD-73 `spec-validate <id> status` and `spec-review <id> status` MUST NOT call a model or write a HIST record. They MUST list each part or rule id of the feature as `passed`, `failed` or `not run`.
- SDD-74 A whole run (no extra token) MUST NOT read, use or change partial results.
- SDD-75 When the feature has no rule ids (SDD-67), `spec-review <id> <rule ids...>` and `spec-review <id> status` MUST be refused before any EXEC call, with a message telling the user to run the whole `spec-review <id>`. No HIST record is written (D-046).
- SDD-76 `spec-review` (whole or partial, but not `status`) MUST be refused, after the SDD-67 argument checks and before any EXEC call, unless the feature status is `ready` or `implemented`. On `draft` the message MUST point to `/sdd spec-validate <id>`. No HIST record is written (D-046).
- SDD-77 The SDD-72 status-only proposal MUST accept `yes`, `no` and `edit` only (SDD-49). `redo` on it MUST show the valid answers and keep waiting.
- SDD-78 A partial run MUST compare the SDD-71 fingerprint taken at run start with the current files again when the run completes. If they differ, it MUST record no partial result (the SDD-57 HIST record is still written), warn that the files changed during the run, and MUST NOT propose SDD-72.
- SDD-79 The service MUST tell the screen whether an approval answer calls a model: true only for `redo` (first word, any case) on a proposal that accepts it, false for `yes`, `no`, `edit`, invalid answers and the SDD-77 status-only proposal (used by TUI-35, D-048).
- SDD-80 The service MUST tell the screen which approval answers the waiting proposal accepts: `yes`, `no`, `redo`, `edit` (SDD-49), or `yes`, `no`, `edit` on the SDD-77 status-only proposal (used by TUI-62, D-051).

### Result summary (issue #24, D-052)

Checking subcommands: `spec-validate`, `spec-review` and `review`, whole or partial (SDD-66), but not `status` (SDD-73). Completed run: the EXEC call ended in success (EXEC-3, EXEC-4 excluded). File block: from a `=== FILE: <path> ===` line to its `=== END FILE ===` line (SDD-45).

- SDD-81 The built-in instruction of every checking subcommand (SDD-41, SDD-69) MUST ask for the problems in this format, placed before the SDD-54 verdict line: a `=== PROBLEMS ===` line, then one problem per line as `<n>. <text>` numbered from 1, then a `=== END PROBLEMS ===` line. On `pass` the block MAY be left out. `spec-review` gaps and `review` findings use the same block; a `review` finding puts its severity in its text.
- SDD-82 The problem list MUST be read from the last `=== PROBLEMS ===` block of the output. Inside it, each line of the form `<n>. <text>` (optional indentation, a number, a dot, a space, non-empty text) is one problem, kept in order; other lines are ignored. The list is unreadable when the block is missing, unclosed or has no problem line. Reading it MUST NOT change the verdict (SDD-54) or the proposal (SDD-45). Marker lines MAY have trailing whitespace.
- SDD-83 After a completed run of a checking subcommand, MUST show one summary block:
  - a header line `── <subcommand> <id>: <PASS|FAIL> ` followed by `─` characters; a partial run adds its part or rule ids after the id (`── spec-validate SETUP rules: FAIL `); `review` has no id (`── review: FAIL `);
  - when no `VERDICT:` marker was found, the line `no VERDICT marker found; counted as fail` (SDD-54);
  - on `fail`, `Problems:` then each problem indented by two spaces as `<n>. <text>`, or, when the list is unreadable (SDD-82), `Problems: could not be extracted; see the answer above`;
  - when a proposal waits for approval, `Proposed changes:` then each proposed file path indented by two spaces, in diff order;
  - a closing line of `─` characters.
  On `pass` the summary MUST NOT show a problem list, even if the output holds one. Problems are numbered 1, 2, ... in list order, whatever numbers the model wrote. The service fills the header and closing lines to 60 columns; the screen shortens them in narrower windows (TUI-74). A header of 60 columns or more still ends with one `─`.
- SDD-84 The summary MUST come after the diff (SDD-48) and directly before the approval prompt line (`Write these files? ...`, SDD-49). When nothing waits for approval, it MUST be the last part of the run's output, after the outcome lines (for example `review writes nothing`, SDD-70 or SDD-78 messages, or a rejection naming the offending paths, SDD-46). The approval prompt shown again after `edit` (SDD-49) MUST have the summary again, listing the files of the edited proposal. `implement` has no summary and no approval prompt; it ends with the SDD-106 write report (SDD-109).
- SDD-85 The verdict MUST be shown once, in the summary. The separate `verdict: pass|fail` line, its partial form `... for <items>` and its `(no VERDICT marker found ...)` suffix MUST NOT be shown. The model's own `VERDICT:` line stays in the streamed answer as model output (D-052).
- SDD-86 A run that does not complete (cancelled or EXEC error) MUST NOT show a summary. `redo` (SDD-49) starts a new run that shows its own summary.
- SDD-87 While any model-using `/sdd` subcommand streams (SDD-39), including `redo` runs, the content of each file block MUST NOT be shown as it arrives. The `=== FILE: <path> ===` line MUST be shown followed by ` (content hidden; see the diff)`, or ` (content hidden)` for `implement`, which shows no diff (SDD-109); the content and the `=== END FILE ===` line are hidden. Text outside file blocks, `=== DELETE: ... ===` lines and the `VERDICT:` line are shown unchanged. The working indicator (TUI-29, TUI-30) shows the run is still active.
- SDD-88 Hiding MUST be a display filter on the output the SDD service passes to EXEC, in the application layer (ARCH-3, SDD-60). EXEC streaming (EXEC-2), cancellation, errors and usage (EXEC-3..5, SDD-39) are unchanged; the service still receives the full answer for parsing (SDD-45, SDD-54, SDD-82), and HIST (SDD-57) is unchanged. Routing requests (ROUTE) are not filtered.
- SDD-89 The filter MUST work on whole lines and MUST recognize file block markers exactly as the SDD-45 parser does (a `\r\n` ending counts as a line break, trailing whitespace after the closing `===` is allowed), so that a line is a marker for both or for neither. Outside a block, when a chunk ends in an unfinished line that could still become a `=== FILE: <path> ===` line (it is a prefix of `=== FILE: `, or starts with it), MUST hold that text back until the next chunk or the end of the stream decides it. Inside a block, only an `=== END FILE ===` line ends hiding; any other line, including another `=== FILE: ` line, stays hidden as content (the parser then treats the block as unclosed, SDD-90). At the end of a completed stream, held text that is not a marker MUST be shown.
- SDD-90 After a completed run, if the proposal is read (SDD-45), the hidden content MUST NOT be shown at any point; the diff (SDD-48) shows the changes. If the proposal cannot be read and a file block was hidden (including one left unclosed), MUST show the complete raw answer once, under the line `raw answer (the proposal could not be read):`, and write nothing (SDD-45). If no file block was hidden, the answer is already on screen and MUST NOT be shown again (this satisfies SDD-45's raw display, including a `spec-validate` `fail` with no corrected spec). A proposal that is read but rejected (SDD-46, SDD-47, SDD-52, SDD-53, SDD-59) keeps the content hidden. This also applies where there is no diff for the model's text: well-formed file blocks in a `review` or `spec-review` answer, and the spec text of a passing `spec-validate` (SDD-54), are never shown. Where the tool proposes only a status change (a passing `spec-validate` or `spec-review`), the proposal from the model is not used: the raw answer is still shown, and the status change is still proposed.
- SDD-91 When a run is cancelled or ends in an EXEC error, hidden content MUST NOT be shown. If `<n>` is 1 or more, MUST show `<n> lines of file content were hidden and not shown` after the EXEC-3 or EXEC-4 outcome. `<n>` counts the content lines of every block of that run, closed or not, including an unfinished last line; it excludes the `=== FILE: ` and `=== END FILE ===` lines. Nothing is written.
- SDD-92 The service MUST give the screen the diff, the summary lines, the verdict and the approval prompt line as separate parts, so the screen never finds them by matching text (used by TUI-74, TUI-75).

### Withdrawn and checkable rules (issue #25, D-058)

A removed rule keeps its line and id as a withdrawn rule. Active rule: any rule id of SDD-67 that is not withdrawn. The checkable-rule question (SDD-99) relies on the model's judgment: it reduces rules that `spec-review` cannot check but does not guarantee to find them. The tool does not check rules against files itself.

- SDD-93 A withdrawn rule MUST be recognized only in this exact form: a list item in the `## Rules` section that starts with the rule id as in SDD-67, then one space, then `(withdrawn)` in lowercase, then either the end of the line or a space and free text (the reason, optional). A `\r\n` ending and trailing whitespace are allowed. Any other form (for example `(Withdrawn)`, `[withdrawn]`, no space before the marker) is an active rule.
- SDD-94 The `spec <id>` change instruction (SDD-64) MUST say: to remove a rule, replace its line with `- <ID>-<n> (withdrawn) <reason>`; never delete a rule line; never reuse or reactivate a withdrawn id; a new rule takes the number after the highest existing rule id, withdrawn ones included; acceptance criteria that cite only withdrawn rules MAY be removed.
- SDD-95 A `spec <id>` proposal MUST be rejected whole, naming the ids, when a rule id of the current feature file is missing from it (SDD-64), or when a rule that is withdrawn in the current file is not withdrawn (SDD-93) in the proposal.
- SDD-96 `spec-review <id> <rule-id ...>` naming a withdrawn rule MUST be refused before any model call with `<rule-id> is withdrawn` and the list of active rule ids (SDD-67). No HIST record is written. SDD-71..73 count active rule ids only, so SDD-72 proposes `implemented` without the withdrawn ones, and `status` does not list them. A feature whose rules are all withdrawn has no rule ids (SDD-75).
- SDD-97 The whole `spec-review` instruction (SDD-41) MUST name the feature's withdrawn rule ids, when there are any, and say they need no coverage and are not gaps. A whole `pass` then proposes `implemented` as SDD-54.
- SDD-98 When the feature has withdrawn rules, the instructions of `spec-validate` (whole and every part, SDD-69) and `implement` MUST name them. `spec-validate`: they are not checked and need no acceptance criterion. `implement`: they MUST NOT be built, and code and tests that only serve them MAY be removed (within SDD-46 paths, by rewriting files; SDD-47 still forbids deletion).
- SDD-99 The instruction of the whole `spec-validate` and of its `rules` part MUST list the feature's `modules` entries as read from the front matter (or say there are none) and MUST ask, for each active rule, whether it can be checked from the files under those entries alone, as `spec-review` sees them (SDD-41, SDD-42). A rule that cannot be checked MUST be asked for as a problem (SDD-81) with a suggested fix: reword the rule, add the path to `modules`, or move it to Out of scope.
- SDD-100 The built-in `specs/templates/feature.md` and `specs/templates/change.md` (SDD-35) MUST describe the SDD-93 form and say that a removed rule keeps its line and id. Existing projects keep their templates (SDD-36 never overwrites).

### Direct implement writes (issue #32, D-059)

`implement` writes its proposal without a diff or approval prompt; the user reviews and undoes the change with git. SDD-48, SDD-49 and SDD-50, and the SDD-84 prompt placement, do not apply to `implement`; they still apply to every other subcommand (D-035). Every write safeguard stays: SDD-46, SDD-47, SDD-51, SDD-55, SDD-59, SDD-61, SDD-65. Dirty file: a file that git reports as modified, staged or untracked (not ignored). Write report: the SDD-106 block.

- SDD-101 `implement` MUST write a proposal that passes its checks (SDD-103) without showing a diff or asking for approval. It MUST NOT offer `redo` or `edit`; to retry, the user runs `/sdd implement <id>` again. `roadmap`, `spec`, `spec-validate` and `spec-review` keep the SDD-48..50 approval, and `/sdd init` keeps its confirmation (SDD-36).
- SDD-102 After the SDD-34, SDD-55 and SDD-38 checks and before building the context (SDD-41..43), `implement` MUST run SDD-108's `git status` on the feature's `modules` entries. If any file under them is dirty, MUST refuse, naming those files and asking the user to commit or stash them first. No model is called and no HIST record is written (D-046).
- SDD-103 After a completed run (EXEC-3, EXEC-4 excluded), the proposal MUST be parsed (SDD-45) and checked against SDD-46, SDD-47, SDD-59 and SDD-61, then SDD-108's `git status` MUST be run again on the proposed paths. The whole proposal MUST be rejected, nothing written, and the offending paths named, when any path fails those checks, is dirty (files changed during the run; the message asks to commit or stash), or is an existing git-ignored file (the message says git cannot restore it). A proposed path that does not exist yet MAY be created even if git would ignore it.
- SDD-104 When git reports that the project dir is not inside a git work tree, SDD-102 and SDD-103's git checks MUST be skipped and the files written; the write report MUST include `warning: not a git repository; files were written with no git safety net`. When git cannot be run (for example not installed) or fails for any other reason, or when `GIT_DIR` or `GIT_WORK_TREE` is set, even to an empty value (git's paths could not be trusted), MUST refuse and write nothing, naming the error: before the model call for SDD-102 (no HIST record), after it for SDD-103.
- SDD-105 Files MUST be written atomically one by one (SDD-51, FILE-2), in proposal order. A proposed file whose content equals its current content MUST NOT be written. At the first failed write the tool MUST stop; the files after it are not written. In the SDD-106 report, a file after it whose content equals its current content is still listed `unchanged`, not `not written`.
- SDD-106 After writing (or a failed write), MUST show the write report as the last part of the run's output: a header `── implement <id>: written ` (or `── implement <id>: write failed `) filled with `─` as in SDD-83 (TUI-74); then one line per proposed file in proposal order, indented by two spaces: `created <path> (+<a> -0)`, `modified <path> (+<a> -<r>)`, `unchanged <path>`, or `not written <path>` with `: <error>` on the file whose write failed; then the SDD-104 warning when it applies; then the SDD-107 next-step line; then a closing line of `─`. `<a>` and `<r>` are the added and removed lines of the same line diff SDD-48 uses.
- SDD-107 The next-step line MUST be `Next: run your tests, review with git diff, undo with git restore (delete created files), then /sdd spec-review <id>` in a git work tree, and `Next: run your tests, then /sdd spec-review <id>` outside one (SDD-104).
- SDD-108 The git check MUST run `git status --porcelain=v1 -z --untracked-files=all --ignored -- <paths>` directly (no shell) in the project dir, behind the SDD-60 git interface, so tests use a fake. Ignored entries (`!!`) count only for SDD-103's existing-ignored check. It MUST NOT stage, commit or change git state (SDD-58).
- SDD-109 `implement` MUST NOT show an SDD-83 summary (it is not a checking subcommand). File contents stay hidden while streaming (SDD-87) and MUST NOT be shown afterwards, also when the proposal is rejected (SDD-90); an unreadable proposal is shown raw as SDD-90. A rejection or refusal MUST be the last part of the run's output.
- SDD-110 An `implement` model run MUST write exactly one SDD-57 HIST record with `sdd` = `implement` and the EXEC outcome as its status. The write outcome (written, rejected, failed) and file names MUST NOT be recorded (HIST-3).
- SDD-111 `implement` MUST hold the SDD-40 single-run lock from its start until the write report, rejection or refusal is shown; nothing waits for approval afterwards, so SDD-79 and SDD-80 do not apply. Ctrl+C while the model streams cancels as EXEC-3 and writes nothing; once writing starts, it MUST NOT be interrupted.
- SDD-112 The service MUST give the screen the write report as separate parts (header, file lines, warning, next-step line, closing line), so the screen never finds them by matching text (like SDD-92, used by TUI-77).

## Out of scope

Agentic tool-calling loops. A file or folder as `spec-review` input (D-045). A command to show the full raw answer of a run later (D-052). Running tests, linters or builds. Deleting files. Git commit or stage. An option to keep the approval prompt for `implement` (`--review`, a later candidate, D-059). Checking dirty files outside the feature's `modules`. Diff or patch proposals. Multiple projects per session. Writing outside the allowed paths.

## Impacts (written as V2 amendments in each file, D-041)

- `common/project.md` principle 2 and ARCH-7: user config files stay never-written; project files are written only with approval (D-035).
- `common/config-files.md`: new "project files" section (SDD-35, SDD-46).
- ROUTE-7, D-005: `/sdd` is a new tool command that runs models via ROUTE resolution and EXEC.
- ROUTE-9, EXEC-7: exception for SDD prompts (SDD-44).
- HIST-1: optional `sdd` field (SDD-57).
- CFG-5: `sdd` object in `strategies.json` (D-034).
- TUI-8: `/help` lists `/sdd`. TUI-19: SDD approval prompt variant (SDD-49), not shown for `implement` (TUI-77). TUI: suspend the screen while the editor runs. TUI-14: SDD-40.
- `common/conventions.md`: SDD-56's and SDD-108's git calls as the only allowed external commands besides the editor (SEC-6, ARCH-12).
- `common/project.md` principle 2, ARCH-11, FILE-5, DOC-14: `implement` writes without approval (D-059).

## Acceptance criteria

Tests use a temp project dir, a fake provider, a fake editor and a fake git (TEST-2).

- AC1 (SDD-31,32): `/sdd foo` lists subcommands. In an empty dir, `/sdd spec x` is refused and points to `/sdd init`.
- AC2 (SDD-35,36): in an empty dir, `/sdd init` then `yes` creates all SDD-35 files, and no model is called. With an existing `AGENTS.md`, it is listed as skipped and its bytes are unchanged. Answering `n` creates nothing.
- AC3 (SDD-33): `/sdd spec ../draft.txt` with that file present sends its content. `/sdd spec add login page` sends the text. `/sdd spec` is refused.
- AC4 (SDD-37,38): with no `sdd` object, `implement` uses `/code`'s model and `spec` uses `/reason`'s. With `"sdd": {"review": "/fast"}`, `review` uses `/fast`'s model. With `/code` disabled, `/sdd implement AUTH` is refused naming `/code` and "disabled".
- AC5 (SDD-41,42): `/sdd implement AUTH` with `modules: [src/auth]` sends `src/auth/login.go` but not `src/other/x.go`, a git-ignored `src/auth/.env`, or a binary `src/auth/logo.png`.
- AC6 (SDD-43): a module folder over the cap is refused before any provider call, naming the largest file.
- AC7 (SDD-45): unparsable model output is shown raw; no file changes.
- AC8 (SDD-46,47): an `implement` proposal for `README.md`, `../x`, `.git/config`, a symlink pointing outside, or a deletion is rejected whole, and nothing is written.
- AC9 (SDD-48,49,51): a `spec` proposal shows the new feature file and the index diff. `yes` writes both. `no` writes nothing. `redo shorter` calls the provider again with the previous proposal and `shorter` in the prompt. `maybe` shows the valid answers and keeps waiting.
- AC10 (SDD-49,50): the fake editor changes a path to `README.md`; the re-check rejects the proposal. With no editor variable set, `edit` shows a message and keeps waiting. The temp file is gone afterwards and had mode `0600`.
- AC11 (SDD-53): a `spec` proposal reusing id `AUTH` already in the index is rejected. A new spec is written with status `draft` in the front matter and the index.
- AC12 (SDD-54): `spec-validate AUTH` with verdict `pass` proposes `ready` in both places. With `fail`, it shows the problems and the proposed spec stays `draft`. With no marker, it is treated as `fail`.
- AC13 (SDD-54): `spec-review AUTH` with `pass` proposes `implemented`; with `fail`, nothing is written.
- AC14 (SDD-55): `/sdd implement AUTH` on a `draft` spec is refused.
- AC15 (SDD-56): with the fake git returning no diff, `review` calls no model. Outside a git repo, or in a repo with no commit, it is refused. With a diff touching `src/auth/x.go`, the prompt includes the AUTH spec. Nothing is written.
- AC16 (SDD-40): while `/sdd spec x` streams, `/sdd review` and `/code hi` are refused, and `/models` runs.
- AC17 (SDD-57): three SDD model runs produce three history lines with `sdd` set and no file or prompt text.
- AC18 (SDD-59): after a full init → spec → validate → implement → spec-review cycle, `models.json` and `strategies.json` are byte-identical, and only allowed paths changed in the project dir.
- AC19 (SDD-61): model output containing a unified diff instead of full content is shown raw and nothing is written. `implement` on a module with a 500 KB file is refused, naming it.
- AC20 (SDD-62): a context of 399 KB calls the provider; 401 KB is refused before any call.
- AC21 (SDD-55,63): `/sdd implement AUTH` on an `implemented` AUTH is refused with a message pointing to `/sdd spec AUTH <change>`.
- AC22 (SDD-64): `/sdd spec AUTH add rate limit` sends the AUTH file and `change.md`. After `yes`, AUTH's status is `draft` in the front matter and the index, and existing rule IDs are unchanged. A proposal that renames the id, or edits an existing line of `decisions.md`, is rejected whole. `/sdd spec auth add rate limit` (lowercase) creates a new spec instead.
- AC23 (SDD-65): an `implement` proposal for `test/auth_test.go` with `modules: [src/auth]` is rejected; `src/auth/auth_test.go` is accepted.
- AC24 (SDD-66,69,70): `/sdd spec-validate FASTAPI rules` with verdict `pass` calls the provider once, proposes no file change, and the prompt does not ask for a corrected spec.
- AC25 (SDD-71,72): after `rules`, `acceptance` and `consistency` each pass on an unchanged FASTAPI file, the third run proposes status `ready` in the front matter and the index. `no` writes nothing.
- AC26 (SDD-71,73): after `rules` and `acceptance` pass, editing the FASTAPI file makes `/sdd spec-validate FASTAPI status` show all three parts `not run`, with no provider call and no history line.
- AC27 (SDD-71): `acceptance` passes, then a `rules` run ends with `stream failed: ended early`; `status` shows `acceptance` `passed` and `rules` `not run`.
- AC28 (SDD-67): `/sdd spec-review FASTAPI FASTAPI-9` (no such rule) and `/sdd spec-validate FASTAPI style` are refused with the valid list, and no provider is called.
- AC29 (SDD-71,72): `spec-review FASTAPI FASTAPI-1 FASTAPI-2` passes, then a file under FASTAPI's modules changes; `status` shows both `not run`.
- AC30 (SDD-66,74): after some partial runs, `/sdd spec-validate FASTAPI` and `/sdd spec-review FASTAPI` behave as before (AC12, AC13), and `status` still shows the earlier partial results.
- AC31 (SDD-75): on a feature whose `## Rules` has no `<ID>-<n>` items, `/sdd spec-review NORULES NORULES-1` and `/sdd spec-review NORULES status` are refused with a message naming `/sdd spec-review NORULES`; no provider call, no history line.
- AC32 (SDD-76): with FASTAPI `draft`, `/sdd spec-review FASTAPI` and `/sdd spec-review FASTAPI FASTAPI-1` are refused, pointing to `/sdd spec-validate FASTAPI`; no provider call, no history line. With FASTAPI `ready`, both call the provider. With FASTAPI `draft`, `/sdd spec-review FASTAPI FASTAPI-9` is refused as an unknown rule id (SDD-67 checks come first).
- AC33 (SDD-77): on the SDD-72 proposal, `redo` shows `yes`, `no`, `edit` and keeps waiting with no provider call; `yes` writes the status.
- AC34 (SDD-78): the fake provider edits the FASTAPI file while streaming a `pass` for the last missing part; the run shows a "files changed" warning, `status` shows that part `not run`, and no status change is proposed.
- AC35 (SDD-79): on a whole-run proposal `redo` and `REDO more` call a model, `yes`, `no`, `edit` and `maybe` do not; on the SDD-77 status-only proposal `redo please` does not.
- AC36 (SDD-80): a waiting whole-run proposal reports `yes`, `no`, `redo`, `edit`; the SDD-72 status-only proposal reports `yes`, `no`, `edit`.
- AC37 (SDD-81): the built-in instructions of whole and partial `spec-validate`, `spec-review` and `review` contain `=== PROBLEMS ===` and `=== END PROBLEMS ===`; those of `roadmap`, `spec` and `implement` do not.
- AC38 (SDD-82,83,84): a fake `spec-validate SETUP` answer with a two-problem block, a corrected `specs/features/setup.md` and `VERDICT: fail` shows, after the diff and directly before `Write these files?`: `── spec-validate SETUP: FAIL `, `Problems:`, `  1. <first>`, `  2. <second>`, `Proposed changes:`, `  specs/features/setup.md`, `  specs/index.md` (when changed), then the closing line.
- AC39 (SDD-87,90): in AC38, the corrected spec's content lines appear only in the diff; the streamed part shows `=== FILE: specs/features/setup.md === (content hidden; see the diff)` and no `=== END FILE ===`.
- AC40 (SDD-83,85): a fake `spec-validate` answer with `VERDICT: pass` shows a header ending in `PASS`, no `Problems:` line, and no line starting with `verdict:`. The answer's `VERDICT: pass` line is still in the streamed text.
- AC41 (SDD-82,83): a fake `fail` answer with no `=== PROBLEMS ===` block, and another with an unclosed block, each show the full answer text outside file blocks and `Problems: could not be extracted; see the answer above`; the header ends in `FAIL`. A fake `pass` answer with no block still ends in `PASS`.
- AC42 (SDD-90): a fake `spec-validate` `fail` answer with an unclosed file block shows `raw answer (the proposal could not be read):` followed by the whole answer, and nothing is written.
- AC43 (SDD-83,84): a fake partial `spec-validate SETUP rules` `fail` answer with one problem shows `── spec-validate SETUP rules: FAIL `, the problem, no `Proposed changes:`, and the summary as the last block. The SDD-72 status-only proposal shows `Proposed changes:` with the feature file and `specs/index.md` before `Write these files?`.
- AC44 (SDD-83,84): a fake `review` `fail` answer with two findings shows `review writes nothing`, then the summary `── review: FAIL ` with both findings, with no `Proposed changes:`. A missing `VERDICT:` line shows `no VERDICT marker found; counted as fail` in the summary.
- AC45 (SDD-89): a fake provider streams `=== FI`, `LE: a.md ===\nsecret\n=== END`, ` FILE ===\ndone`; the screen never shows `secret` or a `=== FI` fragment alone, and shows the hidden-content line and `done`. A chunk `== not a marker` ending the stream is shown.
- AC46 (SDD-87,109): a fake `spec-validate` `fail` answer shows `=== FILE: specs/features/auth.md === (content hidden; see the diff)` while streaming and the content only in the diff. A fake `implement` answer shows `=== FILE: src/auth/x.go === (content hidden)` and its content is never shown. A fake `/code` routing answer containing a `=== FILE: x ===` block is shown unchanged.
- AC47 (SDD-86,91): Ctrl+C while a fake answer is inside a file block, after 3 hidden lines, shows the cancel outcome, `3 lines of file content were hidden and not shown`, no summary, and writes nothing. A fake `provider_failure` at the same point gives the same line.
- AC48 (SDD-88): after AC38 with fake usage 3/2/5, the usage line names the model and 3/2/5 (EXEC-5), and `history.jsonl` gains exactly one line holding the HIST-1 fields and `sdd` = `spec-validate` (HIST-11, HIST-12), with status success, tokens 3 and 2, and none of the answer's problem or file text (HIST-3).
- AC49 (SDD-89): a block opened and closed with `\r\n` endings and trailing spaces after `===` is hidden and read by the parser. The line `=== FILE: a.md` (no closing `===`) is shown, and the lines after it are not hidden.
- AC50 (SDD-89,90): a `spec-validate` `fail` answer with a `=== FILE: ` line inside an open block keeps it hidden while streaming, then shows the whole raw answer once and writes nothing.
- AC51 (SDD-90): a `spec-validate` `fail` answer with no file block shows its text once, with no `raw answer` line.
- AC52 (SDD-91): Ctrl+C after one closed block of 2 content lines and, in a second block, 1 full line and 1 unfinished line shows `4 lines of file content were hidden and not shown`. Ctrl+C right after a `=== FILE: ` line shows no such line.
- AC53 (SDD-83,84): a problem list numbered `3.`, `7.` is shown as `1.`, `2.`. After `edit` on a waiting `spec-validate` proposal, the summary is shown again before the prompt.
- AC54 (SDD-86): `redo` on a `fail` proposal shows a summary with the new run's problems only.
- AC55 (SDD-87): an adapter without streaming shows its answer with file contents hidden.
- AC56 (SDD-90): a passing `spec-validate` answer holding a well-formed file block never shows its content.
- AC57 (SDD-90): a passing `spec-validate` answer with an unclosed file block shows the raw answer and still proposes status `ready`.
- AC58 (SDD-82,83): an indented problem line `  1. x` is read as a problem. A header longer than 60 columns ends with `─`.
- AC59 (SDD-92): a failed `spec-validate` proposal gives its diff, summary, verdict `fail` and prompt line separately; a passing `review` gives a summary and verdict `pass`, with no diff and no prompt.
- AC60 (SDD-94): the `spec <id>` change instruction contains `(withdrawn)` and says never to delete a rule line.
- AC61 (SDD-93,95): SETUP has SETUP-1..4. A `/sdd spec SETUP remove SETUP-4` proposal with `- SETUP-4 (withdrawn) uv manages the lock file` is accepted; after `yes` SETUP is `draft`. A proposal without any SETUP-4 line is rejected whole, naming SETUP-4.
- AC62 (SDD-95): SETUP-4 is withdrawn on disk. A proposal with `- SETUP-4 MUST keep uv.lock`, or with `- SETUP-4 (Withdrawn) x`, is rejected whole, naming SETUP-4. A proposal adding `- SETUP-5 MUST ...` and keeping SETUP-4 withdrawn is accepted.
- AC63 (SDD-93,97): SETUP is `ready` with SETUP-1..3 active and `- SETUP-4 (withdrawn)` (no reason, `\r\n` ending). The whole `spec-review SETUP` prompt names SETUP-4 as withdrawn; a fake `pass` proposes `implemented`.
- AC64 (SDD-96): with AC63's SETUP, `spec-review SETUP SETUP-1 SETUP-2 SETUP-3` passing proposes `implemented` (SDD-72); `spec-review SETUP status` lists SETUP-1..3 only; `spec-review SETUP SETUP-4` is refused with `SETUP-4 is withdrawn` and SETUP-1, SETUP-2, SETUP-3, with no provider call and no history line.
- AC65 (SDD-96,75): a feature whose only rule is withdrawn refuses `spec-review X X-1` and `spec-review X status` as SDD-75.
- AC66 (SDD-98): with AC63's SETUP, the whole `spec-validate`, its `rules`, `acceptance` and `consistency` prompts and the `implement` prompt name SETUP-4 as withdrawn. With no withdrawn rule, none of them mentions withdrawn rules.
- AC67 (SDD-99): with `modules: [pyproject.toml, .python-version]`, the whole `spec-validate SETUP` prompt and the `rules` part prompt list `pyproject.toml` and `.python-version` and ask whether each rule can be checked from them, naming the three fixes. The `acceptance` and `consistency` part prompts do not ask it. With `modules: []`, the prompt says there are none.
- AC68 (SDD-100): after `/sdd init`, `specs/templates/feature.md` and `specs/templates/change.md` contain `(withdrawn)`.
- AC69 (SDD-101,105,106,107,110): AUTH is `ready` with `modules: [src/auth]`, the fake git reports no dirty file. A fake `implement` answer with a new 3-line `src/auth/login.go` and `src/auth/a.go` with one line changed writes both with no prompt and shows `── implement AUTH: written `, `  created src/auth/login.go (+3 -0)`, `  modified src/auth/a.go (+1 -1)`, the git next-step line and the closing line. `history.jsonl` gains one line with `sdd` = `implement` and no file name.
- AC70 (SDD-101,103): `implement` proposals for `README.md`, `../x`, `.git/config` or a `=== DELETE: src/auth/a.go ===` are each rejected whole with no prompt, naming the path; nothing is written.
- AC71 (SDD-102): the fake git reports `src/auth/a.go` modified, or `src/auth/new.go` untracked, before the run: `/sdd implement AUTH` is refused naming that file and asking to commit or stash, with no provider call and no history line. A modified `README.md` (outside `modules`) does not block.
- AC72 (SDD-103): the fake git is clean before the run and reports `src/auth/a.go` modified after it; a proposal for `src/auth/a.go` writes nothing and names it. A proposal changing an existing git-ignored `src/auth/.env` is rejected, saying git cannot restore it. A proposal creating a new ignored `src/auth/cache.txt` is written.
- AC73 (SDD-104,107): the fake git reports "not a git repository": the files are written and the report holds `warning: not a git repository; files were written with no git safety net` and `Next: run your tests, then /sdd spec-review AUTH`. The fake git fails to start: `/sdd implement AUTH` is refused naming the error, with no provider call.
- AC74 (SDD-101): `/sdd spec-validate AUTH` still shows its diff, the summary and `Write these files?`; `/sdd init` still asks for confirmation.
- AC75 (SDD-105,106): the fake writer fails on the second of three files: the header is `── implement AUTH: write failed `, the first file is `created`, the second `not written <path>: <error>`, the third `not written <path>`, and the third file is absent on disk.
- AC76 (SDD-105): a proposed `src/auth/a.go` identical to the current file is listed `unchanged` and its modification time is unchanged.
- AC77 (SDD-111): Ctrl+C while a fake `implement` streams shows the cancel outcome and writes nothing. While it streams, `/sdd review` is refused (SDD-40). After the report, the next `/sdd` command runs.

## Open questions

None for SDD-1..80 (resolved by D-045). SDD-81..92: none (D-052..D-055, D-057). SDD-93..100: none (D-058). SDD-101..112: none (D-059).
