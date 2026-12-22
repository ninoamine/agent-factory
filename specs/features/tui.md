---
id: TUI
status: implemented
version: V1 (+V2 amendments)
depends_on: [CFG, META, STRAT, ROUTE, EXEC, HIST, REFRESH, USAGE]
modules: [cmd/agent-factory, internal/cli]
---
# TUI

Goal: an interactive terminal screen (built with Bubble Tea, D-016) and the app's entry point. Presentation and wiring only; all logic lives in application (ARCH-3).

## Rules

### Layout and dispatch

- TUI-1 `agent-factory` MUST open an interactive screen with a scrollable center output area and a bottom input box.
- TUI-2 MUST classify each submitted line by its first word only: a tool command (ROUTE-7) goes to its application handler with the rest of the line passed through unparsed; everything else goes to ROUTE unchanged, including text with no routing command (refused per ROUTE-3/ROUTE-4). The TUI MUST NOT validate arguments or select models (ARCH-3).
- TUI-3 MUST render tool and model output in the center area. Model output is labeled with the model name. After a successful run MUST render the usage line (EXEC-5).
- TUI-4 MUST render streamed chunks incrementally (EXEC-2).
- TUI-6 MUST prefix every warning line with `warning: ` and every error line with `error: `. Color MAY be added but MUST NOT be the only difference.
- TUI-7 MUST NOT display API keys anywhere (SEC-1).
- TUI-8 `/help` MUST list all tool commands and routing commands.
- TUI-9 `/models` MUST list every configured model with its id, its provider, and the routing commands assigned to it in the active configuration. It MUST NOT show keys (TUI-7).

### Startup

- TUI-10 The screen MUST open before configuration loading and the metadata fetch start, and MUST show a loading line while they run.
- TUI-11 When loading finishes, MUST render its results in the output area in this order: missing-file warnings (CFG-2), configuration errors, metadata warnings (META-8), then the summary (CFG-7).
- TUI-12 A line submitted before loading finishes MUST be refused with a message saying startup is in progress. Nothing is dispatched. If loading fails, the screen MUST show the failure, keep refusing lines with a message saying startup failed, and still exit on Ctrl+C (TUI-17).

### While a request runs

- TUI-13 The input box MUST stay editable while a request runs. `/help`, `/models`, `/suggest` and `/history` (list) MUST run normally and print their output while the stream continues.
- TUI-14 A routing request submitted while a request runs MUST be refused with `error: a request is already running`. Nothing is executed. (Issue #67: REFRESH-11 also refuses it during a `/refresh`.)
- TUI-15 `/history delete` and `/history clear` submitted while a request runs MUST be refused with a message. `/refresh` is refused per REFRESH-9.

### Cancellation and exit

- TUI-5 Ctrl+C while a request runs MUST trigger cancellation (EXEC-3).
- TUI-16 After cancellation, MUST render the EXEC-3 outcome, including the "provider could not be cancelled" notice when it applies, then return to an idle input box.
- TUI-17 Ctrl+C while no request is running MUST exit the app, including during startup loading.
- TUI-18 Ctrl+D on an empty input box MUST exit the app. With text in the input box it MUST do nothing.

### Confirmation prompt

- TUI-19 When the application asks for confirmation (`/history clear`, HIST-6), MUST show its prompt and treat the next submitted line as the answer: `y` or `yes` confirms, anything else cancels. That line MUST NOT be dispatched as a command. Ctrl+C during the prompt cancels the prompt and does not exit the app.

### Scrolling and wrapping

- TUI-20 While the view is at the bottom, new output MUST scroll it to show the newest line. When the user has scrolled up, new output MUST NOT move the view until the user returns to the bottom.
- TUI-21 PgUp and PgDn MUST scroll the output area by one page.
- TUI-22 Long lines MUST soft-wrap to the window width and reflow when the window is resized. Wrapping MUST prefer breaking at spaces; only a word wider than the window is split.
- TUI-23 The `/suggest` JSON block MUST be rendered without any added prefix, label, border or indentation, so that text copied from the terminal at a width of 80 columns or more parses as valid JSON (STRAT-6, STRAT-11). Because TUI-22 breaks at spaces, a long line breaks between JSON tokens. A single string value longer than the window width cannot be kept intact; this is accepted (D-021).

## Out of scope

Mouse UI other than wheel scrolling (TUI-50..53), themes, multi-pane layouts, session persistence, multiline input, configurable keybindings, a `/quit` command (D-005 fixes the tool command list), non-TTY or piped mode.

## Acceptance criteria

Tests render the screen as plain text at a fixed size (80x24 unless stated otherwise), use fake application services and a fake provider, and use no network (TEST-2).

- AC1 (TUI-1): after startup with valid fixtures, the rendered screen has an output area above a one-line input box.
- AC2 (TUI-3,4): a fake provider streams `Hel`, `lo` and then usage 3/2/5. The output shows the model label, then `Hel`, then `Hello`, then the usage line naming the model and 3/2/5.
- AC3 (TUI-5,16): Ctrl+C after the first chunk cancels the fake stream, shows the interrupted outcome, and the input box is idle again. With a non-cancellable fake adapter, the notice is shown.
- AC4 (TUI-9,7): with a fixture key `sk-test-SECRET`, `/models` shows each model's id, provider and assigned commands, and the screen never contains `sk-test-SECRET`.
- AC5 (TUI-7): with a fixture key `sk-test-SECRET`, the startup summary, a fake `auth` error and the `/help` output never contain `sk-test-SECRET`.
- AC6 (TUI-6): a CFG-2 missing-file warning renders with the prefix `warning: `; a fake `provider_failure` error renders with the prefix `error: `. Both hold with `NO_COLOR=1`.
- AC7 (TUI-2): `hello` goes to ROUTE unchanged and its refusal is shown; `/models extra` goes to the `/models` handler with `extra` passed through; neither reaches the provider.
- AC8 (TUI-8): `/help` lists `/refresh`, `/suggest`, `/models`, `/history`, `/help`, `/fast`, `/code`, `/reason`, `/creative`.
- AC9 (TUI-10,11): a fake loader that blocks shows the loading line. Once it is released with one missing file and one metadata warning, the output shows the missing-file warning, then the metadata warning, then the summary.
- AC10 (TUI-12): `/models` submitted while the fake loader blocks is refused, and the `/models` handler is not called. If the fake loader fails instead, the failure is shown, `/models` is refused with a startup-failed message, and Ctrl+C exits.
- AC11 (TUI-13,14): during a fake stream, `/models` prints its list and the stream keeps going; `/code hi` shows `error: a request is already running` and the provider is called only once.
- AC12 (TUI-15): during a fake stream, `/history clear` and `/refresh` are both refused and the history and configuration fakes are not called.
- AC13 (TUI-17,18): Ctrl+C while idle exits; Ctrl+D on an empty input exits; Ctrl+D with `abc` typed does nothing.
- AC14 (TUI-19): after `/history clear`, answering `n` leaves history intact; answering `yes` clears it; answering `/models` cancels the prompt and does not run `/models`; Ctrl+C during the prompt cancels it and the app keeps running.
- AC15 (TUI-20,21): with 100 lines of output, PgUp moves the view up. A new line arriving while scrolled up does not move the view. After scrolling back to the bottom, the next new line is visible.
- AC16 (TUI-22): a 200-character line wraps at 80 columns and reflows to 120 columns after a resize to 120x24. A line of words wraps at a space, not inside a word.
- AC17 (TUI-23): `/suggest capability` output copied from the rendered 80-column screen (the JSON block's lines joined) parses as JSON and passes the `strategies.json` schema, also when a model id makes a JSON line wider than 80 columns (the line breaks between tokens).

## Open questions

None.

## V2 amendments (D-041)

V1 rules above stay unchanged for V1. New IDs never reuse old ones.

- TUI-24 `/help` MUST also list `/sdd` and its subcommands (extends TUI-8).
- TUI-25 When SDD asks for approval (SDD-49), MUST show the proposed files with their diffs, then the answers the proposal accepts (SDD-80): `yes`, `no`, `redo [feedback]`, `edit`, without `redo` on the SDD-77 status-only proposal. The next submitted line is the answer and MUST NOT be dispatched as a command. Ctrl+C at this prompt answers `no` and does not exit the app (like TUI-19). Not shown for `implement` (TUI-77). (Issue #26: TUI-78 supersedes the diff display and answer list; the diff comes only with `show`.)
- TUI-26 For `edit` (SDD-50), MUST suspend the screen, run the editor in the terminal, then restore the screen and show the result. The editor launch sits behind an interface (SDD-60). (Issue #26: also applies to `open` and `/sdd last`, TUI-80.)
- TUI-27 While an SDD subcommand runs or waits for approval, a routing request or another `/sdd` subcommand MUST be refused with an error naming the active subcommand (extends TUI-14). `/help`, `/models`, `/suggest` and `/history` (list) still run (TUI-13). `/history delete`, `/history clear` and `/refresh` are refused (TUI-15, REFRESH-10).
- TUI-28 `/sdd init` confirmation (SDD-36) uses the TUI-19 prompt.

- AC18 (TUI-24): `/help` lists `/sdd`.
- AC19 (TUI-25,26): a fake proposal shows its diff and the four answers; `maybe` re-shows them; `edit` suspends and restores the screen with a fake editor; Ctrl+C answers `no` and the app keeps running. (Issue #26: superseded by AC75 for the diff and the answer list.)
- AC20 (TUI-27): during a fake SDD stream, `/code hi`, `/sdd review`, `/history clear` and `/refresh` are refused; `/models` runs.

### Working indicator (issue #16, D-047)

- TUI-29 While a routing request (ROUTE) or an SDD model run is in progress, MUST show a status line directly above the input box with an animated frame, the word `working`, the elapsed whole seconds since submission (rounded down) and the cancel hint, e.g. `⠹ working... 12s (Ctrl+C to cancel)`. The word `working` MUST be present, so animation or color is not the only signal (like TUI-6).
- TUI-30 The indicator MUST appear as soon as the line is submitted, before the first chunk, and MUST stay visible while chunks stream, until the run ends (TUI-31).
- TUI-31 The indicator MUST disappear when the run succeeds, fails, is cancelled (TUI-16), or stops to wait for an SDD approval (TUI-25). It MUST appear again, with elapsed time restarted at 0, when `redo` starts a new model run.
- TUI-32 The indicator MUST NOT be written to the output area or history; streamed output and copied output stay unchanged (TUI-23).
- TUI-33 The input box MUST stay editable (TUI-13) and scrolling MUST keep working (TUI-20, TUI-21) while the indicator is shown. The output area MUST be one row shorter while the status line is shown, and PgUp/PgDn page size MUST use that height.
- TUI-34 Elapsed time MUST come from an injectable clock, and the frame MUST advance on a tick message, so tests control both.
- TUI-35 An SDD model run is a model-using `/sdd` subcommand (SDD-40) or a `redo` approval answer (SDD-49). Approval answers `yes`, `no`, `edit` and invalid answers MUST NOT show the indicator (D-048).
- TUI-36 The status line MUST be cut to the window width, so the screen never exceeds the window height at any width (keeps TUI-33 true). In a window under 3 rows the status line MUST be left out, because output, status and input rows cannot all fit.

- AC21 (TUI-29,30): a fake provider that has sent no chunk: the rendered screen shows a line containing `working` above the input box; after one tick message the frame character changes.
- AC22 (TUI-29,34): after advancing the fake clock by 12 s, the status line shows `12s`.
- AC23 (TUI-31): after a successful fake stream, after a fake `provider_failure` error, and after Ctrl+C, no line contains `working`.
- AC24 (TUI-31): while a fake SDD proposal waits for approval, no indicator is shown; answering `redo` shows it again starting at `0s`.
- AC25 (TUI-32): after a full fake stream with several ticks, the output area text (and history record) never contains `working` or a spinner frame.
- AC26 (TUI-33): with 100 lines of output and the indicator shown at 80x24, the screen still fits 24 rows, PgUp scrolls by the reduced page, and text typed in the input box is kept.
- AC27 (TUI-35): at a fake approval prompt, answering `yes`, `no`, `edit` or `maybe` shows no line containing `working` while the answer is handled; answering `redo` shows it.
- AC28 (TUI-36): with the indicator shown in a 20x24 window, the screen is 24 rows and the status line is at most 20 columns wide.
- AC29 (TUI-29): after 12.9 s on the fake clock, the status line shows `12s`.
- AC30 (TUI-36): with the indicator active in 20x2 and 20x1 windows, no status line is drawn and the screen has no more rows than at idle.

Out of scope for TUI-29..36: showing model reasoning text, progress percentages, timeout changes.

Open question (proposed answer): the OpenAI-compatible adapter reads only `delta.content`, so reasoning-only phases send no chunk. Unconfirmed; proposed: track as a separate PROV issue, not part of this change.

### Input recall (issue #15, D-049)

Recall list: the submitted lines kept for recall, oldest first. It is not the run history (HIST). Navigating: from an Up that recalls a line until Down passes the newest entry or Enter is pressed. Draft: the input box content when navigating started.

- TUI-37 Every line submitted with Enter MUST be added to the recall list, whatever its outcome, including refused lines (TUI-12, TUI-14, TUI-15) and failed ones. Exceptions: TUI-39, TUI-41.
- TUI-38 An entry MUST hold the line exactly as typed.
- TUI-39 An empty or whitespace-only line MUST NOT be added. A line identical to the newest entry MUST NOT be added again.
- TUI-40 The recall list MUST be kept in memory only and MUST NOT be written to `history.jsonl` (HIST-3) or any other file.
- TUI-41 Answers to the confirmation prompt (TUI-19, TUI-28) and the SDD approval prompt (TUI-25) MUST NOT be added.
- TUI-42 Up and Down MUST do nothing while either prompt of TUI-41 is waiting for its answer.
- TUI-43 Up MUST replace the input box content with the next older entry, starting at the newest. At the oldest entry, or with an empty list, it MUST do nothing.
- TUI-44 While navigating, Down MUST replace the input box content with the next newer entry; past the newest it MUST restore the draft.
- TUI-45 Down while not navigating MUST do nothing.
- TUI-46 After Up or Down changes the input box content, the cursor MUST be at its end.
- TUI-47 Editing a recalled line MUST NOT change its entry. The edit is dropped when Up or Down moves to another entry or to the draft.
- TUI-48 Enter MUST end navigation, so that the next Up recalls the newest entry.
- TUI-49 Up and Down MUST work as above while a request runs (TUI-13). PgUp and PgDn stay as in TUI-21 and TUI-33.

- AC31 (TUI-37,43): submit `/ssd roadmap x`, which is refused; Up: the box shows `/ssd roadmap x`.
- AC32 (TUI-43,44): submit `a`, then `b`. Up: `b`. Up: `a`. Up: `a`. Down: `b`. Down: empty box.
- AC33 (TUI-44,45): with `a` stored, type `dra`; Down: `dra`. Up: `a`. Down: `dra`.
- AC34 (TUI-41): submit `/history clear`, answer `n`; Up: `/history clear`, not `n`.
- AC35 (TUI-40): after submitting `/code secret-text` with a fake provider, `history.jsonl` does not contain `secret-text`, and no other file holds it. A newly started app does nothing on Up.
- AC36 (TUI-39): submit `a`, `a`, an empty line, three spaces. Up: `a`. Up: `a`, and the list holds one entry. Submit `b`, then `a`: Up three times shows `a`, `b`, `a`.
- AC37 (TUI-38): submit `  /models  ` with leading and trailing spaces; Up: the box holds exactly that text.
- AC38 (TUI-46,47): with `a` and `b` stored, Up, type `x` (box: `bx`, so the cursor was at the end); Up: `a`; Down: `b`. Then type `y` and press Enter: `by` is submitted, Up shows `by`, Up shows `b`. Separately, with only `hello` stored, type `d`, press Up, type `!`: the box shows `hello!`.
- AC39 (TUI-48): with `a` and `b` stored, Up twice (`a`), Enter; Up: `a`; Up: `b`.
- AC40 (TUI-37): `/models` submitted while the fake loader blocks is refused (TUI-12); Up: `/models`. During a fake stream, `/code hi` is refused (TUI-14); Up: `/code hi`. A line whose fake run fails with `provider_failure` is recalled too.
- AC41 (TUI-41,42): at the `/history clear` prompt and at a fake SDD approval prompt, with `ye` typed, Up and Down leave `ye` in the box. After answering `yes`, Up shows the command that opened the prompt, not `yes`.
- AC42 (TUI-49): during a fake stream, Up and Down recall lines as in AC32 and the stream keeps going.
- AC43 (TUI-49): with 100 lines of output, Up and Down do not scroll the view; PgUp and PgDn scroll it by one page and leave the input box unchanged.

Out of scope for TUI-37..49: keeping the recall list across sessions, searching it, a size limit.

Open questions for TUI-37..49: none.

### Mouse wheel and scroll hint (issue #17, D-050)

Mouse capture: the app asks the terminal to send it mouse events. Overflow: the wrapped output (TUI-22) has more rows than the output area would have without the hint (the status line of TUI-29 still counted when shown). Scrolled up: there is output below the view.

- TUI-50 With mouse capture on, one wheel step up or down MUST scroll the output area by 3 wrapped lines, stopping at the oldest and newest line. New output follows TUI-20.
- TUI-51 The wheel MUST work as in TUI-50 while a request runs and while a confirmation (TUI-19, TUI-28) or SDD approval (TUI-25) prompt waits. It MUST NOT answer or cancel the prompt.
- TUI-52 With mouse capture on, a mouse event MUST NOT change the input box or the recall list, or start or move recall navigation (TUI-43..48).
- TUI-53 Mouse events other than wheel up and wheel down MUST be ignored.
- TUI-54 Mouse capture MUST be on by default and MUST be off when the environment variable `AGENT_FACTORY_NO_MOUSE` is `1`.
- TUI-55 While there is overflow, MUST show a scroll hint: `PgUp/PgDn or mouse wheel to scroll`, or `PgUp/PgDn to scroll` with mouse capture off. Without overflow, MUST NOT show it.
- TUI-56 While scrolled up, including at the oldest line, the hint MUST start with `newer output below | `.
- TUI-57 The hint MUST be on the single status line directly above the input box. With the working indicator (TUI-29), that line MUST be the indicator, then ` | `, then the hint.
- TUI-58 TUI-33 and TUI-36 MUST apply to the status line when it holds the hint: one output row less, PgUp/PgDn page size using that height, cut at the right end to the window width (so the hint is cut before the indicator), and left out under 3 rows.
- TUI-59 The hint MUST NOT be written to the output area or history, so copied output stays unchanged (TUI-23).
- TUI-60 The README MUST say that with mouse capture on, Shift+drag selects text in many terminals but not all, and that `AGENT_FACTORY_NO_MOUSE=1` turns capture off.

Tests use 80x24 with mouse capture on unless stated otherwise, so the output area has 23 rows without a status line and 22 with one. "100 lines" means lines `1` to `100`.

- AC44 (TUI-50): with 100 lines at the bottom (first visible row `79`), one wheel step up shows `76` first; one step down shows `79` first and `100` last. Further steps down change nothing. After 40 steps up the first row is `1`, and more steps up change nothing.
- AC45 (TUI-50): scrolled up by wheel, a new line `101` does not move the view. After wheeling back to the bottom, a new line `102` is visible.
- AC46 (TUI-51): during a fake stream, wheel up moves the view, the stream keeps going and the view stays put as chunks arrive.
- AC47 (TUI-51): at the `/history clear` prompt and at a fake SDD approval prompt, wheel up and down move the view; history and project files are untouched and the next line `n` or `no` still answers the prompt.
- AC48 (TUI-52): with `a` and `b` in the recall list and `dra` typed, wheel up and down leave `dra` in the box; the next Up shows `b`.
- AC49 (TUI-53): a left click, a drag, a mouse motion and a horizontal wheel event change neither the view nor the input box.
- AC50 (TUI-54): with `AGENT_FACTORY_NO_MOUSE` unset, empty or `0`, mouse capture is on; with `1`, it is off.
- AC51 (TUI-55): with 23 lines of output no hint is shown and all 23 are visible. With 24 lines the screen shows `PgUp/PgDn or mouse wheel to scroll` above the input box and 22 output rows. With capture off it shows `PgUp/PgDn to scroll` and no `mouse`.
- AC52 (TUI-56): with 100 lines, after one wheel step up, and again at the oldest line, the status line starts with `newer output below | `. Back at the bottom it does not.
- AC53 (TUI-55,56): scrolled up, a resize to a window where all output fits removes the hint, including `newer output below`.
- AC54 (TUI-57): with 100 lines and a fake stream, one row holds `working`, then ` | `, then the hint, and the screen is 24 rows.
- AC55 (TUI-58): in a 40x24 window with the indicator and overflow, the status line is at most 40 columns and keeps the whole indicator `⠋ working... 0s (Ctrl+C to cancel)` (any frame). In 20x2 and 20x1 windows no status line is drawn.
- AC56 (TUI-58, TUI-21): with 100 lines and the hint shown, PgUp moves the view up 22 rows and PgDn returns to the bottom.
- AC57 (TUI-59): after scrolling with the hint shown, the output area text and the history record never contain `to scroll` or `newer output below`.
- AC58 (TUI-60): the README contains `Shift` and `AGENT_FACTORY_NO_MOUSE=1` in its keys section.

Out of scope for TUI-50..60: clicking, in-app text selection, scrollbars, configurable keybindings or wheel step. With mouse capture off, what the wheel does is up to the terminal; some send Up/Down keys, which recall input (TUI-43).

Open questions for TUI-50..60: none.

### Input box state (issue #18, D-051)

Prompt: the text before the typed text in the input box. Run in progress: a routing request, a `/sdd` subcommand or an SDD approval answer is executing, including those without the working indicator (TUI-35) such as handling `yes` or `edit`. The action run after a confirmation answer (TUI-19, TUI-28), such as the `/sdd init` file creation, is not a run. Typing columns: window width minus prompt width minus one column for the cursor.

- TUI-61 While a confirmation prompt (TUI-19, TUI-28) waits, the prompt MUST be `(y/n) > `.
- TUI-62 While an SDD approval prompt (TUI-25) waits, the prompt MUST list the answers the proposal accepts (SDD-80): `(yes/no/redo/edit) > `, or `(yes/no/edit) > ` on the SDD-77 status-only proposal. (Issue #26: TUI-79 adds `show` and `open` to the list; on an out-of-date proposal, SDD-143, the list is `(no/show/open) > `.)
- TUI-63 While a run is in progress, the prompt MUST be `(running, Ctrl+C to cancel) > `.
- TUI-64 Otherwise, including during startup loading, the prompt MUST be `> `.
- TUI-65 When several states apply, MUST use the first of TUI-61, TUI-62, TUI-90 (issue #67), TUI-63, which is what Enter and Ctrl+C act on.
- TUI-66 The prompt MUST change as soon as the state changes: back to `> ` after success, error or cancel, and directly between running and approval, including on `redo`.
- TUI-67 The states MUST differ by text. Color MAY be added but MUST NOT be the only difference (like TUI-6).
- TUI-68 A prompt change MUST NOT alter the typed text, the cursor position, the recall list or recall navigation (TUI-37..49). The input box stays editable (TUI-13).
- TUI-69 The prompt MUST NOT be part of the submitted line, the output area, the recall list or history. Echoed lines keep their `> ` prefix.
- TUI-70 In a window of 3 columns or more, the input box MUST stay one row, MUST NOT exceed the window width, and MUST keep the cursor and the typed text around it visible, also after a prompt change or a resize.
- TUI-71 When a prompt of TUI-61..63 would leave fewer than 20 typing columns, MUST show `> ` instead.
- TUI-72 When ROUTE refuses a line (ROUTE-3, ROUTE-4, ROUTE-10) while a run is in progress, MUST show the ROUTE reason unchanged, then `error: a run is still in progress`, followed by ` (/sdd <subcommand>)` when an SDD subcommand is active (TUI-27). Nothing is executed.
- TUI-73 The refusals of TUI-14, TUI-15, TUI-27 and REFRESH-9 MUST keep their wording and MUST NOT get the TUI-72 line.

- AC59 (TUI-63,64,66): before loading finishes the prompt is `> `. With a fake provider that has sent no chunk, and again after one chunk, it is `(running, Ctrl+C to cancel) > `. It is `> ` after a successful run, after a `provider_failure` error and after a run cancelled with Ctrl+C.
- AC60 (TUI-62,66): when a fake SDD proposal waits, the prompt is `(yes/no/redo/edit) > `. `maybe` leaves it there. `redo` shows the running prompt, then the approval prompt again. Separately, `yes` and `no` each show the running prompt while handled, then `> `. (Issue #26: with `show` and `open` the prompt is as in AC75.)
- AC61 (TUI-63): while a fake `yes` or `edit` answer is being handled, the prompt is the running prompt and no line contains `working`.
- AC62 (TUI-62): on a fake status-only proposal the prompt is `(yes/no/edit) > `, also after `redo` is rejected. (Issue #26: with `show` and `open` the prompt is as in AC76.)
- AC63 (TUI-61,64): after `/history clear` and after `/sdd init`, the prompt is `(y/n) > `; after the answer it is no longer shown. After answering `yes` to `/sdd init`, the prompt is `> ` while the files are created and afterwards.
- AC64 (TUI-65): `/history clear` is submitted, then `/code hi` before the confirmation arrives. The prompt is `(y/n) > `. Answering `n` shows the running prompt while the fake stream continues.
- AC65 (TUI-72): during a fake routing run, `hello` shows the ROUTE-4 reason, then `error: a run is still in progress`. During a fake `/sdd spec x` run, the second line is `error: a run is still in progress (/sdd spec)`. In each case the provider is called once in total. `/code` with no text also gets the second line. Idle, `hello` does not.
- AC66 (TUI-73): during a fake stream, `/code hi` shows `error: a request is already running` and no line contains `still in progress`.
- AC67 (TUI-68): with `abc` typed and the cursor after `a`, a run ends: the box still holds `abc` and typing `X` gives `aXbc`. The same holds when an approval prompt appears. A recall navigation started during a run continues after it ends.
- AC68 (TUI-69): after a run, an approval and a confirmation, the output area, recall list and history never contain `(running`, `(yes/no` or `(y/n)`, and echoed lines start with `> `.
- AC69 (TUI-70): at 80x24, with 200 characters typed ending in `END`, in each of the four states (idle, running, approval, confirmation) the input box is one row of at most 80 columns and shows `END`.
- AC70 (TUI-71): in a 51x24 window a run shows the running prompt; in a 50x24 window it shows `> `, and `(y/n) > ` still shows for a confirmation. Typed text stays visible after resizing between the two.

Out of scope for TUI-61..73: themes or colors, changes to the working indicator or scroll hint (TUI-29..36, TUI-50..60), queuing lines during a run, new keybindings.

Open questions for TUI-61..73: none.

### Result summary and diff display (issue #24, D-052)

The summary, hidden file blocks and raw-answer fallback are SDD rules (SDD-81..91); the screen renders them as output lines (TUI-3).

- TUI-74 The SDD-83 header and closing lines MUST be cut to the window width, so each takes one row at any width (they are not wrapped by TUI-22). The `─` filler MUST end the line at the window width, or in a wider window at 60 columns, or one `─` after a header text that is longer (SDD-83). The header's text is cut at the right end when it is wider than the window.
- TUI-75 In SDD diffs (SDD-48), lines starting with `+` MAY be green and lines starting with `-` red; in the SDD-83 header, `PASS` MAY be green and `FAIL` and `REJECTED` red. The `+`, `-`, `PASS`, `FAIL` and `REJECTED` text MUST stay, so color is never the only difference (TUI-6). When `NO_COLOR` is set to a non-empty value, MUST NOT add color.
- TUI-76 Color codes and the TUI-74 cut MUST NOT change the text in the output area beyond the cut: text copied from the screen holds the same characters as with `NO_COLOR=1` (keeps TUI-23).

- AC71 (TUI-74): at 80x24 the SDD-83 header and closing line are each one row of 60 columns; at 40x24 each is one row of 40 columns; a header for `spec-validate` with a 50-character id is one row at 40x24.
- AC72 (TUI-75): with a fake `fail` proposal and `NO_COLOR=1`, the rendered screen holds no color codes, every added diff line starts with `+`, every removed line with `-`, and the header ends in `FAIL`.
- AC73 (TUI-75,76): without `NO_COLOR`, the same screen with color codes stripped equals the `NO_COLOR=1` screen.

Out of scope for TUI-74..76: themes or configurable colors, coloring other output, side-by-side diffs, a command to show the hidden raw answer later (D-052).

Open questions for TUI-74..76: none.

### Direct implement writes (issue #32, D-059)

- TUI-77 `/sdd implement` MUST NOT show an approval prompt or the `(yes/no/redo/edit) > ` prompt (TUI-25, TUI-26, TUI-62 do not apply, SDD-101). The prompt MUST stay the running prompt (TUI-63) through the git checks, the model run and the writes, and return to `> ` when the write report, rejection or refusal is shown (SDD-106, SDD-109). TUI-27 refusals apply until then. The write report's header and closing lines are cut like TUI-74; in the header, `written` MAY be green and `write failed` red, under TUI-75's rules.

- AC74 (TUI-77): a fake `implement` run shows the running prompt, then the write report and `> `, with no `Write these files?` line and no `(yes/no` prompt. At 40x24 the report's header and closing lines are each one row of 40 columns. During the run, `/sdd review` is refused naming `/sdd implement`.

### Next step and reading results (issue #26, D-060)

- TUI-78 At an SDD approval prompt (extends TUI-25), MUST show the short file list (SDD-119), then the SDD-83 summary, then the answers the proposal accepts (SDD-80, SDD-121): `yes`, `no`, `redo [feedback]`, `edit`, `show`, `open`, without `redo` on the SDD-77 status-only proposal, and only `no`, `show`, `open` on an out-of-date proposal (SDD-143). The full diff MUST appear only after `show` (SDD-120), and then TUI-75's coloring applies to it. In the short list, `+<a>` MAY be green and `-<r>` red under TUI-75's rules; the text stays (TUI-6).
- TUI-79 The TUI-62 prompt MUST list the same answers: `(yes/no/redo/edit/show/open) > `, or `(yes/no/edit/show/open) > ` on the status-only proposal. TUI-71 still applies. `show` and `open` MUST NOT show the working indicator (TUI-35) and MUST keep the approval state: the prompt stays `(...) > ` and the next line is still an approval answer (TUI-25, TUI-61..65).
- TUI-80 `open` and `/sdd last` MUST suspend the screen, run the editor and restore the screen as TUI-26 does, then show the lines the service returns (SDD-124: no editor, no result yet, editor failed). The suspend and restore sit in the editor interface (SDD-60) and are covered by its own test (TUI-26). The editor launch sits behind the SDD-60 interface.
- TUI-81 The `next: ...` line (SDD-113) MUST be the last line of the run's output, wrapped like other output (TUI-22), and the prompt MUST return to `> ` after it (TUI-61). `/help` MUST list `/sdd last` with the other subcommands (extends TUI-24). For `implement` the write report's `Next:` line (SDD-107) is its next line, so no `next:` line follows the report (SDD-113).
- TUI-82 When a confirmation (TUI-19, TUI-28) is declined or cancelled with Ctrl+C and the service gave a decline line (SDD-114, `/sdd init` declined: `next: /sdd init`), MUST show `cancelled` and then that line as the last line of the output.

- AC75 (TUI-78,79): a fake proposal shows `  changed specs/index.md (+1 -1)`, the summary, and the prompt `(yes/no/redo/edit/show/open) > `, with no diff lines. `show` prints the diff and the prompt stays; with `NO_COLOR=1` no color codes appear.
- AC76 (TUI-79): a fake status-only proposal shows `(yes/no/edit/show/open) > `; `redo` is refused and the prompt stays. At 50x24 the prompt falls back to `> ` as TUI-71 and `show` still works.
- AC77 (TUI-80): with a fake editor, `open` and `/sdd last` each suspend and restore the screen once and show no `working` line; with no editor variable the `no editor: set VISUAL or EDITOR to open the result` line shows and the prompt is unchanged.
- AC78 (TUI-81): after a fake `/sdd review` run the last output row is `next: /sdd review`, followed by the prompt `> `; `/help` lists `/sdd last`.
- AC79 (TUI-82): answering `no` to the `/sdd init` confirmation, or Ctrl+C at it, shows `cancelled` then `next: /sdd init` as the last output line. A `/history clear` confirmation shows only `cancelled`.
- AC80 (TUI-79,71): at 52x24 the approval prompt is `(yes/no/redo/edit/show/open) > `; at 51x24 and 50x24 it is `> ` and `show` still works. `open` and `/sdd last` show no `working` line.

Open questions for TUI-78..82: none (D-060).

Open questions for TUI-77: none.

### Staged spec-validate (issue #50, D-065)

- TUI-83 During a staged run (SDD-146), the working indicator (TUI-29) MUST stay visible from the submission until the run ends or waits for approval, also between calls, with the elapsed time counted from the submission and not restarted by a new part or a retry (amends TUI-31, TUI-35). A parallel run (SDD-188) also shows exactly one indicator, from the submission until the whole run ends or waits for approval, also while blocks are printed and with several calls and waits in progress; Ctrl+C (TUI-16) acts on the whole run (D-075).

- AC81 (TUI-83): with a fake staged run whose first call fails and is retried, a line containing `working` is shown during the retry and between parts, the elapsed time does not go back, and no line contains `working` once the approval prompt shows.
- AC93 (TUI-83): with three fake calls in progress, exactly one line contains `working`; it stays until the last part ends.

### Requests too big for the model (issue #58, D-069)

- TUI-84 `/help` MUST list `/sdd plan` and `/sdd spec-staged` (extends TUI-24). During a staged spec run (SDD-168) the working indicator behaves as in TUI-83. Its approval prompt is `(yes/no/edit/show/open) > ` (amends TUI-79).

- AC82 (TUI-84): `/help` lists both subcommands; a fake `spec-staged` run shows `working` between calls and its approval prompt has no `redo`.
- TUI-85 With `failover: true`, the working indicator (TUI-29) MUST stay visible through waits and switches until the whole request or model run ends, with elapsed time not restarted by an attempt (amends TUI-31). Ctrl+C during a wait returns the input box to idle (TUI-16).

- AC83 (TUI-85, EXEC-20): with a fake clock, a line containing `working` is shown during the wait; Ctrl+C then shows the interrupted outcome, no further call is made and the input box is idle.
- TUI-86 `/models` MUST list an enabled command for the first listed model only, or for every listed model when `failover` is true (amends TUI-9, CFG-15). A command unusable by CFG-10 is listed as before.

- AC84 (TUI-86): `/code` with `["a", "b"]` is listed for `a` only; with `failover: true`, for both.

### Usage (issue #66, D-073)

- TUI-87 `/help` MUST list `/usage` (extends TUI-8).
- TUI-88 `/usage` MUST run normally while a request runs (extends TUI-13) and while an SDD subcommand runs (extends TUI-27). It shows no working indicator of its own. At a prompt that takes the next line as its answer (TUI-19, TUI-25), it is an answer like any other line.
- TUI-89 The `/usage` table MUST be rendered with aligned columns, padded with spaces. A row wider than the window wraps as TUI-22; no cell is cut.

- AC85 (TUI-87): `/help` lists `/usage`.
- AC86 (TUI-88): during a fake stream and during a fake SDD run, `/usage` prints its table, the stream keeps going and the provider is called only once.
- AC87 (TUI-89): at 160 columns, each column of a two-model table starts at the same position in every row; at 40 columns every cell's full text is still present.

### Usage endpoints (issue #67, D-074)

`/usage` is waiting from its submission until its output is shown, when it calls at least one usage endpoint (USAGE-20).

- TUI-90 While `/usage` is waiting and Ctrl+C has not cancelled its calls, the prompt MUST be `(usage, Ctrl+C to cancel) > `, in the TUI-65 order. TUI-66 to TUI-71 apply to it. Lines submitted meanwhile are handled as usual, except as TUI-92 says. With no endpoint to call, the prompt does not change.
- TUI-91 Ctrl+C while `/usage` is waiting MUST cancel only its endpoint calls (USAGE-31): it MUST NOT cancel a running request or SDD run, nor exit the app (amends TUI-5, TUI-17). The next Ctrl+C acts as usual. At a confirmation or approval prompt, Ctrl+C acts on that prompt first (TUI-19, TUI-25). Exiting the app MUST also cancel the calls.
- TUI-92 While `/usage` is waiting, another `/usage` MUST be refused with `error: /usage is already running`, and `/refresh` with `error: /refresh is refused while /usage is running`. While a `/refresh` is in progress, a `/usage` that would call a usage endpoint (USAGE-20) MUST be refused with `error: /usage is refused while /refresh is running`, so that a call never mixes the old and the new configuration. A `/usage` with no endpoint to call runs normally.
- TUI-93 The endpoint table (USAGE-22) MUST be rendered as TUI-89 says, with its own column widths.

- AC88 (TUI-90): with a fake endpoint that stalls, the prompt is `(usage, Ctrl+C to cancel) > `; once it answers, the output is shown and the prompt is `> `. With no `usage` block, that prompt never appears.
- AC89 (TUI-91): during a fake stream, `/usage` waits on a stalled endpoint. The first Ctrl+C shows the USAGE-3 table and the cancelled warning, the stream goes on and the prompt is `(running, Ctrl+C to cancel) > `; the second cancels the stream. With no request running, the first Ctrl+C does not exit and the second does.
- AC90 (TUI-91): `/history clear` waits for its answer while `/usage` is waiting: Ctrl+C cancels the confirmation and the endpoint call goes on.
- AC91 (TUI-92): while `/usage` is waiting, `/usage` and `/refresh` each show their error and the endpoint receives one request in total; `/code hi` runs normally. While a fake `/refresh` is blocked, `/usage` shows its error and calls no endpoint, also after a second `/refresh` has been refused; once the refresh ends, `/usage` runs. With no endpoint to call, `/usage` runs during the refresh.
- AC92 (TUI-93): at 160 columns, each column of the endpoint table starts at the same position in every row; at 40 columns every cell's full text is still present.

Open questions for TUI-90..93: none (D-074).
