# agent-factory guide

This guide explains how the pieces fit together, exactly how `/suggest` decides, and walks through a complete setup with [Groq](https://groq.com) (free tier available).

## 1. The mental model

agent-factory never picks a model for you. You type a **routing command** and the tool sends your prompt to the model assigned to that command.

```
/code write a Go function that reverses a string
 │     └── the prompt (sent to the model, without the command)
 └── routing command → looks up strategies.json → one model (more only with failover)
```

Three files in `~/.agent-factory/` (or `$AGENT_FACTORY_HOME`) drive everything:

| File | Who writes it | Role |
|---|---|---|
| `models.json` | you | **What exists**: providers (URL, key) and models (+ optional metadata) |
| `models-metadata.json` | the tool | **What we know**: capabilities, speed, pricing per model, generated from `models.json` + provider APIs |
| `strategies.json` | you (usually pasted from `/suggest`) | **What is used**: which model serves each routing command |

Flow: `models.json` → (`/refresh`) → `models-metadata.json` → (`/suggest`) → text you paste into `strategies.json` → (`/refresh`) → active.

Rules worth knowing:

- Routing commands are fixed: `/fast`, `/code`, `/reason`, `/creative`. Matching is case-sensitive.
- No command, or an unknown/disabled/unassigned one → the request is refused, nothing is sent.
- With several models listed for a command, only the **first** is used, with no fallback and no retry (except the single retry of `/sdd spec-validate <id> auto`), unless the command sets `"failover": true`. Then a short rate limit is waited out once and failures move to the next listed model; your prompt and `/sdd` file context may go to every provider in the list. See [Rate limits and failover](../README.md#rate-limits-and-failover).
- `"sddMaxParallel": 2` or `3` (top level of `strategies.json`, default 1) runs the parts of `/sdd spec-validate <id> auto` at the same time. With failover, the parts start on different models of the list, so your file context can reach several providers in one run. Parallel calls finish sooner but save no quota and can hit a rate limit faster. See [Parallel parts](../README.md#parallel-parts).
- Every request is independent: no conversation memory.

Diagrams of what happens between your prompt and the provider: [model interactions](model-interactions.md).
- The tool never writes `models.json` or `strategies.json`. Edits only take effect after `/refresh`.

## 2. How `/suggest` decides

`/suggest <cost|speed|capability>` reads `models-metadata.json`, prints a `strategies.json` and the reason for each choice. It writes nothing and sends no request. With no or an invalid argument it prints usage; it never guesses.

Only models that have **some** metadata are considered. A model with no capabilities, speed or pricing at all is never suggested.

For each of the four commands (`/fast`, `/code`, `/reason`, `/creative`) it picks **one** model (or none):

### `/suggest cost`

- Cost of a model = `inputPer1M + outputPer1M` (USD per million tokens).
- Picks the model with the lowest cost. Ties: the first in the file.
- A model missing either price is ignored. If no model has both prices, every command is left **unassigned**; the tool will not claim a cost advantage it cannot prove.
- The same model is chosen for all four commands (cost does not depend on the command).

### `/suggest speed`

- Uses only the `speed` values `fast` > `medium` > `slow` (case-insensitive). Any other value counts as unknown.
- Picks the fastest. Ties: the first in the file. If no model has a valid speed, commands are left unassigned.
- Same model for all four commands.

### `/suggest capability`

Each command needs one **capability tag**:

| Command | Required tag |
|---|---|
| `/fast` | `speed` |
| `/code` | `code` |
| `/reason` | `reasoning` |
| `/creative` | `creative` |

- Picks the **first** model (in `models.json` order) whose `capabilities` list contains the tag (case-insensitive).
- If no model has the tag, that command is left unassigned and the reason says so.
- This is the only strategy that can give different models to different commands. **Order matters**: put your preferred model first.

> Note the tag for `/fast` is `speed` (not `fast`), and for `/reason` it is `reasoning` (not `reason`).

### Reading the output

```
Suggested strategies.json (capability):

{ ...JSON... }

Reasons:
- /fast: groq/gpt-oss-20b. First model with the "speed" capability tag.
- /creative: unassigned. No known model has the "creative" capability tag.

Paste into ~/.agent-factory/strategies.json, then run /refresh.
```

Unassigned commands appear as `"enabled": false, "models": []`.

### Where does metadata come from?

Per field (`capabilities`, `speed`, `pricing`), your values in `models.json` **always win** over what the provider API returns. A missing value stays unknown; nothing is invented. `models-metadata.json` records the `sources` (`api` or `user`) of each field. Many providers expose no capabilities or speed through their API, so **you should declare them yourself** (see below), otherwise `/suggest capability` and `/suggest speed` have nothing to work with.

```json
"metadata": {
  "capabilities": ["code", "reasoning"],
  "speed": "medium",
  "pricing": { "inputPer1M": 0.15, "outputPer1M": 0.6 }
}
```

All fields are optional. `pricing` replaces API pricing as a whole block.

## 3. Tutorial: first run with Groq

### Step 1: get a key

Create an API key at <https://console.groq.com/keys>.

### Step 2: install

Download the binary for your platform from the [GitHub Releases](https://github.com/ninoamine/agent-factory/releases) page (Linux, macOS, Windows), then:

Linux and macOS:

```sh
chmod +x agent-factory-linux-amd64
./agent-factory-linux-amd64 --version
```

Windows (PowerShell). This downloads the binary, checks it and puts it in its own folder; set `$version` to the release you want:

```powershell
$version = "v2.0.0-rc.6"
$base = "https://github.com/ninoamine/agent-factory/releases/download/$version"
$dir = "$env:LOCALAPPDATA\agent-factory"
New-Item -ItemType Directory -Force $dir
Set-Location $dir
Invoke-WebRequest "$base/agent-factory-windows-amd64.exe" -OutFile agent-factory-windows-amd64.exe -UseBasicParsing
Invoke-WebRequest "$base/checksums.txt" -OutFile checksums.txt -UseBasicParsing
$expected = (Select-String -Path checksums.txt -Pattern "agent-factory-windows-amd64.exe").Line.Split(" ")[0]
(Get-FileHash .\agent-factory-windows-amd64.exe -Algorithm SHA256).Hash -eq $expected
```

The last line must print `True`. If it prints `False`, delete the file and download it again. Then:

```powershell
.\agent-factory-windows-amd64.exe --version
```

To start it from any folder, add its folder to the `PATH`. For the current window:

```powershell
$env:Path += ";$env:LOCALAPPDATA\agent-factory"
```

To keep it, open "Edit environment variables for your account" from the Start menu and add `%LOCALAPPDATA%\agent-factory` to `Path`.

### Step 3: write `models.json`

Linux and macOS:

```sh
mkdir -p ~/.agent-factory
```

Windows (PowerShell); answer Yes when Notepad offers to create the file:

```powershell
New-Item -ItemType Directory -Force "$env:USERPROFILE\.agent-factory"
notepad "$env:USERPROFILE\.agent-factory\models.json"
```

`~/.agent-factory/models.json` (on Windows, `%USERPROFILE%\.agent-factory\models.json`):

```json
{
  "providers": {
    "groq": {
      "type": "openai",
      "baseUrl": "https://api.groq.com/openai/v1",
      "apiKey": "gsk_your_key_here",
      "timeoutSeconds": 120
    }
  },
  "models": [
    {
      "id": "groq/gpt-oss-120b",
      "provider": "groq",
      "model": "openai/gpt-oss-120b",
      "metadata": { "capabilities": ["code", "reasoning"], "speed": "medium" }
    },
    {
      "id": "groq/gpt-oss-20b",
      "provider": "groq",
      "model": "openai/gpt-oss-20b",
      "metadata": { "capabilities": ["speed", "code"], "speed": "fast" }
    },
    {
      "id": "groq/qwen3.8-27b",
      "provider": "groq",
      "model": "qwen/qwen3.8-27b",
      "metadata": { "capabilities": ["code", "creative"], "speed": "fast" }
    }
  ]
}
```

- `type: "openai"` means "any OpenAI-compatible server". Groq is one.
- `id` is the name you use in `strategies.json`. `model` is the exact name sent to Groq.
- Keep this file private: it contains your key. Never commit it.
- Write the key itself. The tool does not read keys from environment variables, and text such as `$env:GROQ_API_KEY` is sent as is.
- On Windows, save as `UTF-8`, not `UTF-8 with BOM` (see [Windows notes](#windows-notes)).

### Step 4: start and generate metadata

Linux and macOS:

```sh
./agent-factory-linux-amd64
```

Windows (PowerShell):

```powershell
.\agent-factory-windows-amd64.exe
```

Wait for the summary to appear. Metadata is generated at startup when absent. Run `/models` to see your models; none is assigned to a command yet.

### Step 5: ask for a suggestion

```
/suggest capability
```

With the file above you get: `/fast` → `groq/gpt-oss-20b`, `/code` → `groq/gpt-oss-120b` (first with `code`), `/reason` → `groq/gpt-oss-120b`, `/creative` → `groq/qwen3.8-27b`.

Try `/suggest cost` and `/suggest speed` to compare.

### Step 6: apply it

Copy the JSON block into `~/.agent-factory/strategies.json`. On Windows, open that file from a second PowerShell window:

```powershell
notepad "$env:USERPROFILE\.agent-factory\strategies.json"
```

Then in the tool:

```
/refresh
```

You can edit the file freely first, for example to force a different model on one command.

### Step 7: use it

```
/reason say hello
/code write a Go function that reverses a string
/reason why is the sky blue?
/fast one-line summary of what a mutex is
```

`/history` lists past runs (model, token counts, status; never your prompts or answers).

`/usage` shows how much you have used each model, against any `limits` you declare in `models.json`, and whether it is rate limited. If your provider has a usage URL, it can show that too. See [Usage and limits](../README.md#usage-and-limits).

### Keys

Enter sends. Up/Down recall previously sent lines (kept in memory only, lost on exit). PgUp/PgDn scroll. Ctrl+C cancels a running request (exits when idle). Ctrl+D on an empty input exits.

### Windows notes

- **Terminal**: use Windows Terminal or PowerShell. WSL is not needed.
- **SmartScreen**: the binary is not signed, so Windows may warn when it was downloaded with a browser. Check the hash first, then choose "More info" and "Run anyway", or run `Unblock-File .\agent-factory-windows-amd64.exe`.
- **`chmod 600` warning**: the tool always warns that `models.json` has permissions 0666. Windows does not use these permission bits and has no `chmod`, so ignore it. Keep the file in your user folder.
- **`invalid character '\ufeff'`**: the file was saved with a byte order mark. Save it again as `UTF-8`. In Windows PowerShell 5.1, `Set-Content -Encoding UTF8` adds this mark, so use an editor instead.
- **Selecting text**: the tool captures the mouse for the wheel. Try Shift+drag, or turn capture off before starting with `$env:AGENT_FACTORY_NO_MOUSE = "1"`.
- **`/sdd`**: it needs `v2.0.0-rc.1` or later. `/sdd review` and `/sdd implement` also need [Git for Windows](https://gitforwindows.org), with `git` on the `PATH`.
- **Editor for `/sdd`**: the answers `edit` and `open`, and `/sdd last`, need `EDITOR` or `VISUAL`. The command must wait until you close the file, and its path must not contain spaces. With VS Code:

  ```powershell
  $env:EDITOR = "code --wait"      # this window only
  setx EDITOR "code --wait"        # new windows
  ```

## 4. Troubleshooting

| Symptom | Likely cause |
|---|---|
| `stopped at the output limit; raise maxOutputTokens for this model or use a model with a larger context` | The answer was cut off. Set a higher `maxOutputTokens` on that model in `models.json`, then `/refresh`. If that does not help, use a model with a larger context |
| `/suggest` says it cannot read `models-metadata.json` | Fix `models.json`, run `/refresh`, retry |
| A command is unassigned after `/suggest capability` | No model declares the matching tag (`speed`, `code`, `reasoning`, `creative`); add it in `models.json` metadata |
| `/suggest cost` assigns nothing | No model has both `inputPer1M` and `outputPer1M`; add `pricing` |
| Edits have no effect | Run `/refresh` |
| Refused: "unknown/disabled/unassigned command" | Check `strategies.json` has `"enabled": true` and a model for that command; commands are case-sensitive |
| Provider error mentions rejected key / unknown model | Check `apiKey` and the exact `model` name |
| `type` missing error | Every provider needs `"type"`: `anthropic`, `openai` or `ollama` |

Other providers (Anthropic, OpenRouter, Ollama, ...) are covered in the [README](../README.md#providers).

## 5. Next: build a project with `/sdd`

Once your models work, the [SDD tutorial](tutorial-sdd.md) walks through spec-driven development with `/sdd`: a small FastAPI and PostgreSQL API built from an empty folder, step by step, with the usual errors and their fixes.
