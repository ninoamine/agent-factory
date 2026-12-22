# agent-factory

Run several AI models as one team from a terminal. You choose the model for each request with an explicit routing command; nothing is chosen for you.

New here? Read the **[guide](docs/guide.md)**: how routing and `/suggest` work, and a step-by-step Groq tutorial. To build a project with `/sdd`, follow the **[SDD tutorial](docs/tutorial-sdd.md)**: a small FastAPI API from an empty folder to two implemented features. To see how requests reach models and come back, see [model interactions](docs/model-interactions.md).

## Install and run

Requires Go (see `go.mod`).

```sh
CGO_ENABLED=0 go build -o agent-factory ./cmd/agent-factory
./agent-factory            # opens the interactive screen
./agent-factory --version
```

Release binaries (Linux, macOS and Windows; amd64 and arm64 except Windows, amd64 only) are attached to each GitHub Release for a `v*` tag. Tags containing a `-` (such as `v1.0.0-rc.1`) are published as pre-releases.

### Windows

Use the release binary `agent-factory-windows-amd64.exe` in PowerShell, preferably inside Windows Terminal. WSL is not needed; inside WSL, use the Linux binary.

1. Download the binary and `checksums.txt` from the same [release](https://github.com/ninoamine/agent-factory/releases), then check the hash. This must print `True`:

   ```powershell
   $expected = (Select-String -Path checksums.txt -Pattern "agent-factory-windows-amd64.exe").Line.Split(" ")[0]
   (Get-FileHash .\agent-factory-windows-amd64.exe -Algorithm SHA256).Hash -eq $expected
   ```

2. Run it from its folder, or put it in a folder on your `PATH`. The binary is not signed, so SmartScreen may warn when it was downloaded with a browser.

   ```powershell
   .\agent-factory-windows-amd64.exe --version
   ```

3. Create the configuration folder, then add `models.json` and `strategies.json` to it:

   ```powershell
   New-Item -ItemType Directory -Force "$env:USERPROFILE\.agent-factory"
   ```

API keys go in `models.json`; the tool does not read them from environment variables. The [guide](docs/guide.md#3-tutorial-first-run-with-groq) shows every step with Windows commands, and its [Windows notes](docs/guide.md#windows-notes) list the known limits and what `/sdd` needs.

### The screen

The screen has a scrollable output area and an input box at the bottom. Configuration loads in the background after the screen opens; type once the summary appears.

## Files in `~/.agent-factory/`

Set `AGENT_FACTORY_HOME` to use another directory.

| File | Owner | Purpose |
|---|---|---|
| `models.json` | you | providers, API keys, models, optional metadata |
| `strategies.json` | you | which model serves each routing command |
| `models-metadata.json` | tool | generated model metadata |
| `history.jsonl` | tool | one line per request (no prompt or response text) |

The tool never writes `models.json` or `strategies.json`. Use `/suggest`, paste the result into `strategies.json`, then run `/refresh`.

## Commands

Routing commands start a request. The rest of the line is the prompt:
`/fast`, `/code`, `/reason`, `/creative`

Tool commands:

| Command | What it does |
|---|---|
| `/help` | list all commands |
| `/models` | list models, providers and assigned routing commands |
| `/suggest <cost\|speed\|capability>` | show a suggested `strategies.json` |
| `/refresh` | reload both files and refresh metadata; new requests are refused until it ends |
| `/history` | list runs; `/history delete <id>`; `/history clear` (asks to confirm) |
| `/usage` | your use per model, declared limits, what remains, rate-limit status and, when configured, what usage endpoints report (see below); no model call |
| `/sdd` | spec-driven development in the current directory (see below) |

Keys: Enter sends, Up/Down recall previously sent lines (kept in memory only), PgUp/PgDn or the mouse wheel scroll the output, Ctrl+C cancels a running request (or exits when idle), Ctrl+D on an empty input exits. The input prompt shows when a request is running or an answer is expected (windows too narrow for it show `> `).

When output does not fit the window, a line above the input box says how to scroll, and whether newer output is below.

To scroll with the wheel the app captures the mouse. Shift+drag still selects text in many terminals, but not all. Set `AGENT_FACTORY_NO_MOUSE=1` to turn mouse capture off; selection then works as usual, and what the wheel does is up to your terminal.

## Spec-driven development (`/sdd`)

`/sdd` helps you build a product with specs. The project dir is the directory you launched `agent-factory` from. Run `/sdd` to list the subcommands. For a walkthrough from an empty folder, with the usual errors and their fixes, see the [SDD tutorial](docs/tutorial-sdd.md).

| Subcommand | What it does |
|---|---|
| `/sdd init` | creates `AGENTS.md` and a `specs/` skeleton from built-in templates; lists what it will create and skip, asks first, never overwrites; no model call |
| `/sdd roadmap <input>` | updates `specs/roadmap.md` (and appends to `specs/decisions.md`) |
| `/sdd plan <input> [into <N>]` | splits a request into small features, each with its dependencies, modules and a short ready-to-copy `/sdd spec` command (description cut to 80 characters); `into <N>` (2 to 10) asks for that many; one feature for a request listing several actions shows a notice instead of a command; one call, writes nothing |
| `/sdd spec <input>` | writes a new feature spec with status `draft` |
| `/sdd spec <id> <input>` | changes an existing spec and resets it to `draft` |
| `/sdd spec-staged <input>` | writes a new spec in several short calls (outline, rules, acceptance criteria), then asks for one approval (no `redo`). After a failed step, the same command resumes; `spec-staged reset` drops the draft. The draft is kept in memory only |
| `/sdd spec-validate <id>` | checks a spec; on `pass` proposes status `ready` (an `implemented` spec keeps its status) |
| `/sdd implement <id>` | writes code and tests under the feature's `modules` folders, with no approval prompt; only for a `ready` feature |
| `/sdd spec-review <id>` | checks the code against the spec; on `pass` proposes status `implemented` |
| `/sdd spec-validate <id> rules\|acceptance\|consistency` | checks one part only; writes nothing. When all three parts pass on the unchanged spec, proposes status `ready` |
| `/sdd spec-validate <id> auto` | runs the parts not yet passed, in order; after a broken stream or a timeout, retries that part once on the same model; can run the parts [at the same time](#parallel-parts) |
| `/sdd spec-review <id> <rule-id> ...` | checks the code for the listed rules only; writes nothing. When every rule passes on unchanged files, proposes status `implemented` |
| `/sdd spec-validate <id> status`, `/sdd spec-review <id> status` | lists each part or rule as passed, failed or not run; no model call |
| `/sdd review` | takes no argument (like `init` and `last`); reviews the uncommitted changes (`git diff HEAD --relative` plus untracked files; paths are relative to the project dir); writes nothing |
| `/sdd last` | opens the last result (the full model answer, the diff and the summary) in `$VISUAL` or `$EDITOR`; no model call; kept in memory only |

When a `spec` or `roadmap` run ends with a broken stream, a timeout or the output limit, the tool says the request may be too large for the model and suggests how to split it. A new `spec` also warns first when the input is over 1500 characters or has 4 or more list items.

`<input>` is free text, or a single file path (read only). `<id>` is a feature id from `specs/index.md`.

To remove a rule, keep its line as `- <ID>-<n> (withdrawn) <reason>` (lowercase marker; the reason is optional). A spec change that deletes a rule line or brings a withdrawn rule back is rejected; so is the corrected spec of a failed `spec-validate`. `spec-review` and `spec-validate` skip withdrawn rules, `implement` does not build them, and `spec-review <id> <withdrawn-id>` is refused. `spec-validate` also asks the model whether each rule can be checked from the files in `modules`; this depends on the model and may miss some.

Partial runs are for models or providers that cannot finish a whole run (for example `stream failed: ended early`). Their results live in memory only and are cleared when the spec changes (for `spec-review`, also when a file in the feature's modules changes). A run that fails or is cancelled records nothing. Writing the status does not clear them: after you answer `yes`, `status` still lists the results and adds `(status is now ready)` or `(status is now implemented)`. The tool proposes a status only for a forward move (`spec-validate` from `draft`, `spec-review` from `ready`); otherwise it says `status stays <status>`. The whole run (no extra argument) ignores partial results.

`/sdd implement` writes its files directly; review them with `git diff` and undo with `git restore` (delete created files). It refuses to start while files under the feature's `modules` have uncommitted changes, so commit or stash first. It writes nothing if a target file changed during the run or is an existing git-ignored file. Outside a git repository it writes with a warning that there is no safety net; if `git` cannot run, or `GIT_DIR` or `GIT_WORK_TREE` is set, it refuses. It ends with a report of each file (created, modified, unchanged or not written) with added and removed line counts. To retry, run the command again.

Every other file change needs your approval. The tool lists each proposed file with its added and removed line counts, then you answer `yes`, `no`, `redo [feedback]`, `edit` (opens the proposal in `$VISUAL` or `$EDITOR`), `show` (prints the full diff and keeps waiting) or `open` (opens the last result in your editor, like `/sdd last`). Nothing is written before `yes`. If a file the proposal would write changes while it is built or while it waits, `yes`, `redo` and `edit` write and run nothing and says which files changed; the proposal is then out of date, so answer `no` and run the command again. For every subcommand, files are written atomically, deletions and paths outside the allowed ones for that subcommand are rejected, and `models.json` and `strategies.json` are never written. Only one `/sdd` subcommand runs at a time. Each request goes to one model and adds one line to `history.jsonl`, with an `sdd` field and no text. A run can make several requests: `spec-validate <id> auto`, `spec-staged`, or a command with [failover](#rate-limits-and-failover).

While a `/sdd` run streams, the content of proposed files is hidden; it appears in the diff (never for `implement`, which shows none), or raw if the proposal cannot be read. After `spec-validate`, `spec-review` and `review`, a summary shows `PASS` or `FAIL`, the numbered problems and the proposed files, just above the approval prompt, or at the end when there is nothing to approve. Problems in a dependency feature are listed apart as `Dependency problems:`, and a proposal that touches a dependency's file is rejected whole. A rejection says what happened, that nothing was written and what to do. Every run ends with a `next: <command>` line. Added and removed diff lines and the verdict are colored; set `NO_COLOR` to turn that color off.

Each subcommand uses a routing command. Defaults: `implement` uses `/code`; the others use `/reason`. Override them with an optional `sdd` object in your `strategies.json`:

```json
"sdd": { "implement": "/code", "review": "/fast" }
```

Keys: `roadmap`, `plan`, `spec`, `spec-staged`, `spec-validate`, `implement`, `spec-review`, `review`. Values: `/fast`, `/code`, `/reason`, `/creative`. A prompt may hold at most 400 KB of text; the tool refuses before calling the model and names the largest files. Files ignored by `.gitignore` and binary files are never sent. The only external commands the tool runs are `git` for `/sdd review` and `/sdd implement` and your editor for `edit`.

### Parallel parts

An optional `sddMaxParallel` in `strategies.json`, next to the `sdd` object, lets the parts of `/sdd spec-validate <id> auto` run at the same time:

```json
"sddMaxParallel": 3
```

It is an integer from 1 to 3; the default, 1, runs one part at a time. It changes no other command.

Above 1:

- Progress, wait, retry and switch lines name their part and appear as they happen. Answers do not stream: each part's result is shown whole once it ends, always in the order `rules`, `acceptance`, `consistency`.
- With [failover](#rate-limits-and-failover), the parts are spread over the `models` list: `rules` starts at the first model, `acceptance` at the second, `consistency` at the third, wrapping around. Without failover every part uses the first model.
- When a part does not pass, parts already running finish and are recorded, but no new part starts. The next `auto` runs what is left.
- Ctrl+C cancels every running call. Results already recorded stay.

Parallel calls finish sooner but use the same quota, and can hit a provider's rate limit faster.

## Providers

Each provider in `models.json` needs a `type`. Three are built in:

| `type` | Talks to | Default `baseUrl` |
|---|---|---|
| `anthropic` | Anthropic Messages API | `https://api.anthropic.com` |
| `openai` | any OpenAI-compatible `/chat/completions` server (OpenAI, OpenRouter, Groq, Mistral, DeepSeek, vLLM, LM Studio, ...) | `https://api.openai.com/v1` |
| `ollama` | Ollama native API | `http://localhost:11434` |

```json
{
  "providers": {
    "anthropic":  { "type": "anthropic", "apiKey": "<your key>" },
    "openrouter": { "type": "openai", "baseUrl": "https://openrouter.ai/api/v1", "apiKey": "<your key>" },
    "local":      { "type": "ollama", "timeoutSeconds": 300 }
  },
  "models": [
    { "id": "or/sonnet", "provider": "openrouter", "model": "anthropic/claude-sonnet-5-5" },
    { "id": "qwen", "provider": "local", "model": "qwen3:32b", "maxOutputTokens": 4096 }
  ]
}
```

Provider fields: `type` (required), `baseUrl`, `apiKey` (optional; local servers need none), `timeoutSeconds` (1 to 3600, default 60: how long the tool waits for the first byte and between streamed pieces; there is no limit on the total length).
Model fields: `id` (what you put in `strategies.json`), `provider`, `model` (the exact name sent to the provider; defaults to `id`), `maxOutputTokens` (sent when set; Anthropic defaults to 8192).

Failures are shown with the provider name and a reason (rejected key, unknown model, rate limit, unreachable, no response, output limit). An answer cut off by the output token limit is a failure: the text already shown stays on screen (`/sdd` hides file contents while streaming), `/sdd` writes and records no result from it, and you raise `maxOutputTokens` or use a model with a larger context. Unless a command opts in to [failover](#rate-limits-and-failover), the tool never switches to another model, and it never retries, except in `/sdd spec-validate <id> auto`, which retries a part once after a broken stream or a timeout.

## Rate limits and failover

A command in `strategies.json` may list several models. Only the first is used unless it sets `"failover": true`:

```json
"/code": { "enabled": true, "failover": true, "maxWaitSeconds": 30, "models": ["groq/model-a", "local/model-b"] }
```

With failover on:

- On HTTP 429 with at most `maxWaitSeconds` left of its `Retry-After`, counted from when the response headers arrived (0 to 300, default 30; 0 never waits), the tool shows the wait, then retries the same model once. Ctrl+C stops the wait.
- A model that is still rate limited, or fails with HTTP 5xx, a timeout, an unreachable provider or a broken stream, is followed by the next one in your order, each in one turn. Every switch is shown. When all fail, each model is listed with its reason.
- There is no switch once answer text has arrived (hidden `/sdd` file content included), nor after a rejected key, an unknown model, another HTTP error, the output limit or a cancel.
- Each request made is one line in `history.jsonl`.
- `spec-validate <id> auto` does not add its own retry. With [parallel parts](#parallel-parts), each part starts at its own place in the list.

**Your prompt, and for `/sdd` your file context, may be sent to every provider in the list.** The same model cannot be listed twice. Failover can be used with a single model, for the wait and retry alone. The configuration summary shows `(failover)`, or which listed models are not used. `/suggest` proposes one model per command and no failover.

## Usage and limits

`/usage` shows one row per model and declared limit: your own use, the limit, what remains and the status. It calls no model.

Limits are optional, on a model or a provider (shared by all its models) in `models.json`. They are for display only and never block a request:

```json
"limits": [
  { "unit": "tokens", "max": 1000000, "windowSeconds": 3600 },
  { "unit": "requests", "max": 60, "windowSeconds": 60 }
]
```

`unit` is `tokens` or `requests`, `max` is at least 1 and `windowSeconds` is 1 to 31536000. All three are required.

- **Your use** counts what `history.jsonl` holds, over a sliding window: not deleted entries, not calls made with other tools, not a request still running. A model without `limits` shows tokens over the last hour.
- **Remaining** is what the provider last reported in its rate-limit response headers (Anthropic and OpenAI-compatible; not Ollama), with its age. Its time window may differ from yours. It is never computed from your limit.
- **Status** is `ok`, `limited` or `unknown` (nothing observed yet). Remaining and status are kept in memory only and cleared by a successful `/refresh`.

### Usage endpoints

Some providers have a URL that reports your real use and quota. Add a `usage` block to the provider in `models.json` and `/usage` shows what it says, in a separate table:

```json
"provider-a": {
  "type": "openai",
  "baseUrl": "https://api.example.com/v1",
  "apiKey": "sk-...",
  "usage": {
    "path": "/v1/usage",
    "mappings": [
      {
        "window": "1d",
        "items": "data",
        "fields": {
          "model": "model_id",
          "tokensUsed": "tokens.used",
          "tokensLimit": "tokens.limit",
          "resetAt": "reset_at"
        }
      }
    ]
  }
}
```

- `path` starts at the root of the `baseUrl` host, not after its path. It can have a fixed query, such as `?period=day`.
- `mappings` has 1 to 20 entries. `window` is a label shown as written. `items` is the dotted path of the list; without it, the answer itself is used.
- `fields` takes `model`, `tokensUsed`, `tokensLimit`, `tokensRemaining`, `requestsUsed`, `requestsLimit`, `requestsRemaining` and `resetAt` (RFC 3339 or Unix seconds). At least one count field is required. Nothing is computed from another value.
- `model` must be the name sent to the API. Without it, the values are shown for `(all models)`.
- A missing value shows `unknown`; a value of the wrong type shows `unknown` with a warning. Numbers sent as text are a wrong type.
- Only `/usage` calls the URL: one `GET` with your provider key, no redirect or retry, at most 10 seconds and 1 MiB. Ctrl+C cancels it without stopping a running request. Some providers need a special key there, and then `/usage` shows `HTTP 401` or `HTTP 403`.

## Upgrading

`type` is now required on every provider in `models.json`. Add it, then run `/refresh`.
