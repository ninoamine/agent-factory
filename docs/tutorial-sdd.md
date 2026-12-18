# Tutorial: build a small API with `/sdd`

This tutorial builds a small REST API for products with FastAPI, uv and PostgreSQL, one `/sdd` step at a time, starting from an empty folder. At the end you have two features, each with a spec, code and tests, and you know what each command does, what it writes and what to do when it fails.

It assumes agent-factory already works with at least one model. If it does not, follow the [guide](guide.md#3-tutorial-first-run-with-groq) first.

The screen output below shows the lines the tool prints. The model's own text, the file names it picks and the line counts will be different on your run.

## Contents

1. [Before starting](#1-before-starting)
2. [Setting up the tool](#2-setting-up-the-tool)
3. [`/sdd init` and `/sdd roadmap`](#3-sdd-init-and-sdd-roadmap)
4. [First feature: a full cycle](#4-first-feature-a-full-cycle)
5. [A second feature that depends on the first](#5-a-second-feature-that-depends-on-the-first)
6. [When something goes wrong](#6-when-something-goes-wrong)
7. [Tips for writing good specs](#7-tips-for-writing-good-specs)
8. [Cheat sheet](#8-cheat-sheet)
9. [The finished project](#9-the-finished-project)

## What the tool does and what you do

The tool reads your specs and code, sends them to a model, and writes the files the model proposes, only on the paths each subcommand allows. It **never runs your commands**: the only programs it starts are `git` (to read the state of your files, never to commit) and your editor.

Everything else is your job: installing tools, `uv add`, starting the database, running the app, running the tests and committing.

## 1. Before starting

### Requirements

- agent-factory, with models configured (see the [guide](guide.md))
- [git](https://git-scm.com)
- [uv](https://docs.astral.sh/uv/) (it installs Python for you)
- PostgreSQL. The simplest way is [Docker](https://docs.docker.com/get-docker/); a local install works too.
- An editor in `$VISUAL` or `$EDITOR` (optional, used by `edit`, `open` and `/sdd last`)

### The project folder

```sh
mkdir products-api && cd products-api
git init
uv init --bare --name products-api
```

`uv init --bare` creates only `pyproject.toml`. Add a `.gitignore`:

```gitignore
.venv/
.env
__pycache__/
.pytest_cache/
```

Then make a first commit:

```sh
git add .
git commit -m "chore: empty project"
```

### Why git matters

- `/sdd implement` writes its files **without asking**. Git is the safety net: you read the change with `git diff` and undo it with `git restore`. It refuses to start while files under the feature's folders have uncommitted changes.
- `/sdd review` reviews your uncommitted changes, so it needs a repository with at least one commit.
- Commit after each step that worked. Then every new step starts from a clean state you can go back to.

## 2. Setting up the tool

### Which model for which subcommand

Each `/sdd` subcommand that calls a model uses one routing command. By default:

| Subcommand | Default routing command | What it needs from the model |
|---|---|---|
| `roadmap` | `/reason` | planning, clear writing |
| `spec` | `/reason` | precise, testable rules |
| `spec-validate` | `/reason` | careful reading, finding gaps |
| `implement` | `/code` | writing complete files, long answers |
| `spec-review` | `/reason` | reading code against rules |
| `review` | `/reason` | reading a diff |

Put your strongest code model on `/code` and your best reasoning model on `/reason` in `~/.agent-factory/strategies.json`. To send a subcommand to another routing command, add an `sdd` object to the same file:

```json
{
  "strategy": "capability",
  "commands": {
    "/fast":     { "enabled": true, "models": ["groq/gpt-oss-20b"] },
    "/code":     { "enabled": true, "models": ["groq/gpt-oss-120b"] },
    "/reason":   { "enabled": true, "models": ["groq/gpt-oss-120b"] },
    "/creative": { "enabled": false, "models": [] }
  },
  "sdd": { "review": "/fast" }
}
```

Keys of `sdd`: `roadmap`, `spec`, `spec-validate`, `implement`, `spec-review`, `review`. Values: `/fast`, `/code`, `/reason`, `/creative`. Keys you leave out keep their default. Run `/refresh` after editing the file.

### A note for small models

- `implement` answers with the **full content** of every file it writes. Set `maxOutputTokens` on the `/code` model in `models.json` high enough (for example `16384`). An answer cut off by that limit is a failure (`stopped at the output limit`), and nothing is written.
- If a provider drops long answers (`stream failed: ended early`), `spec-validate` and `spec-review` can run in smaller parts. See [partial runs](#stream-failed-ended-early).
- A prompt holds at most 400 KB of text. A small project is far below that.

### Start the tool in the project folder

The project folder is the folder you start agent-factory from:

```sh
cd products-api
agent-factory
```

Wait for the configuration summary, then type `/sdd`:

```
SDD subcommands:
  /sdd init
  /sdd roadmap <input>
  /sdd plan <input> [into <N>]
  /sdd spec <input>
  /sdd spec <id> <input>
  /sdd spec-staged <input>|reset
  /sdd spec-validate <id> [rules|acceptance|consistency|status|auto]
  /sdd implement <id>
  /sdd spec-review <id> [rule-id ...|status]
  /sdd review
  /sdd last
Project: not initialized: run /sdd init
```

## 3. `/sdd init` and `/sdd roadmap`

### `/sdd init`

```
/sdd init
```

What you should see:

```
/sdd init will create:
  AGENTS.md
  specs/index.md
  specs/roadmap.md
  specs/decisions.md
  specs/common/project.md
  specs/common/architecture.md
  specs/common/conventions.md
  specs/templates/feature.md
  specs/templates/change.md
  specs/templates/roadmap.md
  specs/features/ (empty directory)
Create them? (yes/no)
```

Answer `yes`. No model is called and no existing file is ever overwritten.

```
created specs/features/
created AGENTS.md
...
next: /sdd roadmap <input>
```

Every run ends with a `next:` line that names the usual next command. `<input>` means "your text here".

The files:

| File | What it is |
|---|---|
| `AGENTS.md` | how a model must work in this project; sent with most prompts |
| `specs/index.md` | the table of features: id, file, status, version, `depends_on`, modules |
| `specs/roadmap.md` | versions and the features planned for each |
| `specs/decisions.md` | one line per decision; the tool only adds lines |
| `specs/common/*.md` | project vision, architecture and conventions; sent with every prompt |
| `specs/templates/*.md` | the shapes the model follows for features, changes and roadmaps |

### Fill in the common specs yourself

The common files hold placeholders like `<rule>`. Replace them now: every later prompt includes them, and a model follows what they say. For this project, for example:

`specs/common/project.md`:

```markdown
# Project

## Vision

A small REST API to create, list, read and delete products. Built to learn spec-driven development.

## Principles

1. Small and readable over clever.
```

`specs/common/architecture.md`:

```markdown
# Architecture

Python 3.12 or later, FastAPI, PostgreSQL through psycopg 3. Code in `app/`, tests in `tests/`.
The app reads the database address from the `DATABASE_URL` environment variable.

## Rules

- ARCH-1 Route handlers MUST NOT build SQL; database code lives in `app/db.py`.
```

`specs/common/conventions.md`:

```markdown
# Conventions

## Code

- CONV-1 Python 3.12 or later, type hints on public functions, formatted with ruff.

## Testing

- TEST-1 Every rule ID has at least one test whose name contains the ID, in lowercase with `_` (for example `test_setup_1_health`).
- TEST-2 Tests use pytest and FastAPI's TestClient, and MUST NOT need a running database.

## Checks

`uv run pytest`
```

Commit:

```sh
git add . && git commit -m "chore: sdd skeleton"
```

### `/sdd roadmap`

```
/sdd roadmap V1: a products REST API. Feature SETUP: FastAPI app with GET /health and the test setup. Feature PRODUCTS: create, list, get and delete products stored in PostgreSQL. Later: authentication, pagination.
```

The model's answer streams in. File contents are hidden while they stream (`=== FILE: specs/roadmap.md === (content hidden; see the diff)`). Then you get a short list of the proposed files and a question:

```
  changed specs/roadmap.md (+9 -6)
  changed specs/decisions.md (+1 -0)
Write these files? valid answers: yes | no | redo [feedback] | edit | show | open
```

The answers, here and at every approval prompt:

| Answer | What it does |
|---|---|
| `yes` / `y` | writes every listed file |
| `no` / `n` | discards the proposal; nothing is written |
| `redo [feedback]` | runs the model again with your feedback, for example `redo keep it shorter` |
| `edit` | opens the proposal in your editor; after you save, it is checked again and you are asked again |
| `show` | prints the full diff and asks again |
| `open` | opens the whole model answer, the diff and the summary in your editor, and asks again |

Nothing is written before `yes`. Use `show` before answering. After `yes`:

```
written: specs/roadmap.md, specs/decisions.md
next: /sdd spec <input>
```

A short roadmap could look like this:

```markdown
# Roadmap

## V1 (current)

- Goal: a REST API to manage products, stored in PostgreSQL.
- Features:
  - SETUP: FastAPI app, GET /health, test setup.
  - PRODUCTS: create, list, get and delete products (depends on SETUP).
- Not now: authentication, pagination, updates.
```

The tool adds decision lines itself, with the next id and today's date, for example `- D-002 2026-12-13 V1 is a products REST API on FastAPI and PostgreSQL; auth and pagination later`. The model can only add lines; it cannot change existing ones.

Commit:

```sh
git add . && git commit -m "docs: roadmap"
```

## 4. First feature: a full cycle

One `/sdd spec` creates **one** feature. A project with two features needs two runs. This section takes `SETUP` through the whole cycle:

```
spec → spec-validate → implement → (you run the tests) → spec-review → commit
draft    ready          ready                            implemented
```

### Add the dependencies yourself

The tool does not run `uv`. Add what SETUP needs:

```sh
uv add fastapi "uvicorn[standard]"
uv add --dev pytest httpx
git add . && git commit -m "chore: add fastapi and pytest"
```

### `/sdd spec`

Be precise in the input: the id you want, the folders, and what must be testable.

```
/sdd spec Feature SETUP. modules: app, tests. A FastAPI app in app/main.py exposed as `app`. GET /health returns 200 with {"status": "ok"}. tests/conftest.py gives a TestClient fixture. Dependencies are already added with uv; do not write rules about pyproject.toml.
```

What you should see:

```
groq/gpt-oss-120b (/sdd spec):
...
=== FILE: specs/features/setup.md === (content hidden; see the diff)
=== FILE: specs/index.md === (content hidden; see the diff)
model: groq/gpt-oss-120b | input tokens: ... | output tokens: ... | total tokens: ...
  new specs/features/setup.md (+28 -0)
  changed specs/index.md (+1 -0)
Write these files? valid answers: yes | no | redo [feedback] | edit | show | open
```

**Read the proposal** before you answer: `show` prints it. Check:

- the id is `SETUP` and the file is under `specs/features/`;
- `modules` lists every folder or file the feature must write (`[app, tests]`);
- each rule is one behavior you could test;
- every rule talks only about files under `modules`.

If something is wrong, `redo <what to fix>` or `edit`. When it is right, `yes`:

```
written: specs/features/setup.md, specs/index.md
next: /sdd spec-validate SETUP
```

The feature now has status `draft`, in its front matter and in `specs/index.md`. A good result looks like this:

```markdown
---
id: SETUP
status: draft
version: V1
depends_on: []
modules: [app, tests]
---
# Project setup

Goal: a FastAPI app that starts and answers a health check, with a test setup.

## Rules

- SETUP-1 `app/main.py` MUST expose a FastAPI instance named `app`.
- SETUP-2 `GET /health` MUST return status 200 with the JSON body `{"status": "ok"}`.
- SETUP-3 `tests/conftest.py` MUST provide a pytest fixture `client` that returns a `TestClient` for `app`.

## Out of scope

Database access, other endpoints, dependency management (done by the user with uv).

## Acceptance criteria

- AC1 (SETUP-1, SETUP-2): with the `client` fixture, `GET /health` returns 200 and `{"status": "ok"}`.
- AC2 (SETUP-3): a test using the `client` fixture runs without starting a server.

## Open questions

None.
```

and in `specs/index.md`:

```markdown
| SETUP | features/setup.md | draft | V1 | none | app, tests |
```

Commit the spec:

```sh
git add . && git commit -m "docs(spec): SETUP"
```

### `/sdd spec-validate`

```
/sdd spec-validate SETUP
```

The model checks the spec: testable rules, unique ids, right `depends_on` and `modules`, no conflict with the roadmap, the decisions or other specs, and whether each rule can be checked from the files under `modules`. The result ends with a summary.

On a pass:

```
  changed specs/features/setup.md (+1 -1)
  changed specs/index.md (+1 -1)
── spec-validate SETUP: PASS ───────────────────────────────
Proposed changes:
  specs/features/setup.md
  specs/index.md
────────────────────────────────────────────────────────────
Write these files? valid answers: yes | no | redo [feedback] | edit | show | open
```

The only change is the status line, `draft` → `ready`. The tool sets statuses itself; it never takes them from the model. Answer `yes`:

```
written: specs/features/setup.md, specs/index.md
next: /sdd implement SETUP
```

On a fail, the summary lists the problems and the model proposes a corrected spec, which stays `draft`:

```
  changed specs/features/setup.md (+3 -2)
── spec-validate SETUP: FAIL ───────────────────────────────
Problems:
  1. SETUP-3 does not say what the fixture is called.
  2. AC2 is not observable.
Proposed changes:
  specs/features/setup.md
────────────────────────────────────────────────────────────
Write these files? valid answers: yes | no | redo [feedback] | edit | show | open
```

The correction must keep every rule: one that drops a rule or brings a withdrawn rule back is rejected whole, and nothing is written. Read the correction with `show`. If you accept it (`yes`), run `/sdd spec-validate SETUP` again. If you would rather fix it yourself, answer `no`, then change the spec with `/sdd spec SETUP <change>` (see [changing a spec](#feature--is-already-implemented-and-how-to-change-an-implemented-spec)) or edit the file by hand, and validate again. A spec is `ready` only after a pass that you approved.

Commit:

```sh
git add . && git commit -m "docs(spec): SETUP ready"
```

### `/sdd implement`

```
/sdd implement SETUP
```

`implement` works only on a `ready` feature, and only when nothing under its `modules` has uncommitted changes. It sends the spec, its dependencies, the common specs and the files already under `modules`, then **writes the model's files directly**, with no approval prompt. It may write only under `modules` (tests included); any other path rejects the whole proposal.

What you should see:

```
groq/gpt-oss-120b (/sdd implement):
=== FILE: app/__init__.py === (content hidden)
=== FILE: app/main.py === (content hidden)
=== FILE: tests/__init__.py === (content hidden)
=== FILE: tests/conftest.py === (content hidden)
=== FILE: tests/test_health.py === (content hidden)
model: groq/gpt-oss-120b | input tokens: ... | output tokens: ... | total tokens: ...
── implement SETUP: written ────────────────────────────────
  created app/__init__.py (+0 -0)
  created app/main.py (+8 -0)
  created tests/__init__.py (+0 -0)
  created tests/conftest.py (+9 -0)
  created tests/test_health.py (+8 -0)
Next: run your tests, review with git diff, undo with git restore (delete created files), then /sdd spec-review SETUP
────────────────────────────────────────────────────────────
```

The status stays `ready`: writing code does not prove it matches the spec.

### Run the code and the tests yourself

Read what was written (`git status`, `git diff`, or open the files), then:

```sh
uv run pytest
uv run uvicorn app.main:app --reload
curl http://127.0.0.1:8000/health      # {"status":"ok"}
```

If the result is wrong, undo and retry:

```sh
git restore .          # undo changed files
git clean -n           # list created files; then git clean -f to delete them
```

then run `/sdd implement SETUP` again, or change the spec first. Each run is a new model call; there is no `redo` for `implement`.

When the tests pass, commit, so the next step starts clean:

```sh
git add . && git commit -m "feat: SETUP"
```

### `/sdd spec-review`

```
/sdd spec-review SETUP
```

The model checks the code under `modules` against each rule. It writes no code. On a pass:

```
  changed specs/features/setup.md (+1 -1)
  changed specs/index.md (+1 -1)
── spec-review SETUP: PASS ─────────────────────────────────
Proposed changes:
  specs/features/setup.md
  specs/index.md
────────────────────────────────────────────────────────────
Write these files? valid answers: yes | no | redo [feedback] | edit | show | open
```

Answer `yes` and SETUP is `implemented`:

```
written: specs/features/setup.md, specs/index.md
next: /sdd review
```

On a fail, the summary lists the gaps and nothing is written. Fix the code (by hand, or by changing the spec and running the cycle again), commit, and review again.

### Commit

```sh
git add . && git commit -m "docs(spec): SETUP implemented"
```

`/sdd review` is optional at this point: it reviews **uncommitted** changes, so run it before a commit when you changed code by hand. It writes nothing.

## 5. A second feature that depends on the first

### Database and dependencies

Start PostgreSQL and add the driver:

```sh
docker run --name products-db -e POSTGRES_PASSWORD=postgres -e POSTGRES_DB=products \
  -p 5432:5432 -d postgres:17
echo 'DATABASE_URL=postgresql://postgres:postgres@localhost:5432/products' > .env
uv add "psycopg[binary]"
git add . && git commit -m "chore: add psycopg"
```

`.env` is in `.gitignore`: it is never committed and never sent to a model.

### `/sdd spec` with `depends_on`

```
/sdd spec Feature PRODUCTS, depends on SETUP. modules: app, tests. A product has id (int, generated), name (non-empty string) and price (number >= 0). POST /products creates one and returns 201 with it; GET /products lists all; GET /products/{id} returns one or 404; DELETE /products/{id} returns 204 or 404. A name that is empty or a negative price returns 422. Database code in app/db.py using psycopg and DATABASE_URL; the table is created at startup if missing. The routes get the store through a FastAPI dependency so tests replace it with an in-memory store and need no database.
```

Check in the proposal (`show`):

- `depends_on: [SETUP]` in the front matter and `SETUP` in the index row;
- `modules: [app, tests]`: PRODUCTS changes `app/main.py`, which belongs to SETUP's folder too. A feature may only write under its own `modules`, so list every folder it must touch;
- the rule about the database is written so it can be checked from `app/db.py`, not from the running database.

`depends_on` decides what the model sees. For `spec-validate`, `implement` and `spec-review` of PRODUCTS, the tool sends the PRODUCTS spec **and the SETUP spec**, plus the files under PRODUCTS' `modules`. It does not send SETUP's code unless it is under those `modules` too, which is the case here (`app`, `tests`).

Then run the same cycle as for SETUP:

```
/sdd spec-validate PRODUCTS
/sdd implement PRODUCTS
```

`implement` rewrites `app/main.py` to add the routes: the report shows it as `modified app/main.py (+12 -1)`.

```sh
uv run pytest
set -a; . ./.env; set +a
uv run uvicorn app.main:app --reload
curl -X POST localhost:8000/products -H 'content-type: application/json' -d '{"name":"pen","price":1.5}'
curl localhost:8000/products
git add . && git commit -m "feat: PRODUCTS"
```

```
/sdd spec-review PRODUCTS
```

When `spec-validate` finds a problem that lies in SETUP rather than in PRODUCTS, it lists it apart:

```
── spec-validate PRODUCTS: FAIL ────────────────────────────
Problems:
  1. PRODUCTS-4 does not give the status code for a missing id.
Dependency problems:
  1. SETUP: SETUP-1 does not say that routers are included in app.
────────────────────────────────────────────────────────────
```

The fix for a dependency problem goes in the dependency's spec: `/sdd spec SETUP <change>`. A proposal that rewrites another feature's spec file is rejected whole.

## 6. When something goes wrong

Every refusal or rejection says what happened, that nothing was written, and ends with a `next:` line. These are the common cases.

### `stream failed: ended early`

For `spec` or `roadmap`, the request may be too large for the model. `/sdd plan <input>` splits it into small features you can spec one at a time (`/sdd plan <input> into 4` asks for four; if a multi-action request comes back as one feature, the tool says so and you can retry with `into <N>`). The printed `/sdd spec` commands are short: add the details with `/sdd spec <id> <change>` afterwards. `/sdd spec-staged <input>` writes one spec in several short calls, resuming after a failed one.

```
error (provider_failure): "groq" stream failed: ended early
nothing was written
next: /sdd spec-validate PRODUCTS
```

The provider closed the connection before the answer was complete. Unless the command has [failover](../README.md#rate-limits-and-failover) on, the tool never switches models, and it only retries in `spec-validate <id> auto`. With failover on, it moves to the next model only if no text had arrived. What to do:

- Run the same command again; this is often a passing problem.
- For `spec-validate`, run all the parts with one command:

  ```
  /sdd spec-validate PRODUCTS auto
  ```

  It runs `rules`, `acceptance` and `consistency` in order, skipping those already passed, and shows `rules, attempt 1/2` before each call. A broken stream or a timeout is retried once on the same model. A `fail` verdict, any other error or a second failure stops the run. When all parts pass, it proposes `ready`.
- If it keeps failing on long answers, run `spec-validate` and `spec-review` in parts. Each part is a smaller answer:

  ```
  /sdd spec-validate PRODUCTS rules
  /sdd spec-validate PRODUCTS acceptance
  /sdd spec-validate PRODUCTS consistency
  /sdd spec-validate PRODUCTS status
  ```

  ```
  /sdd spec-review PRODUCTS PRODUCTS-1 PRODUCTS-2
  /sdd spec-review PRODUCTS PRODUCTS-3
  /sdd spec-review PRODUCTS status
  ```

  `status` lists each part or rule as `passed`, `failed` or `not run`, with no model call. A partial run writes nothing. When the last part passes and all of them passed on unchanged files, the tool proposes the status change (`all parts passed on the current files`). Partial results live in memory only: they are lost when you quit, and cleared when the spec changes (for `spec-review`, also when a file under `modules` changes). Writing the status does not clear them: after `yes`, `status` still lists them and adds `(status is now ready)` or `(status is now implemented)`. A partial pass proposes a status only for a forward move; otherwise it says `status stays <status>`.
- Send the subcommand to another model with the `sdd` object in `strategies.json`, then `/refresh`. For `implement` there are no parts: use a model that can finish, and raise `maxOutputTokens`.

### `stopped at the output limit`

```
error (provider_failure): "groq" stopped at the output limit; raise maxOutputTokens for this model or use a model with a larger context
nothing was written
next: /sdd implement PRODUCTS
```

The answer reached the output token limit, so it is incomplete. Nothing is written or recorded, and it is not retried, also in `spec-validate <id> auto`: the same request would stop at the same place. Set a higher `maxOutputTokens` on the model in `models.json`, run `/refresh`, then run the command again. If that does not help, the prompt and the answer together may fill the context of the model (common with local models): use a model with a larger context. For `spec-validate` and `spec-review` you can also use [partial runs](#stream-failed-ended-early), which give smaller answers.

### `not an allowed path for this subcommand`

```
rejected: offending paths:
  pyproject.toml (not an allowed path for this subcommand)
nothing was written
what to do: fix the paths above, then run /sdd implement PRODUCTS again
next: /sdd implement PRODUCTS
```

Each subcommand may write only some paths. `implement` writes only under the feature's `modules`; `spec` writes one new feature file and `specs/index.md`; and so on. The whole proposal is rejected, not only the wrong file.

Fix it:

- If the feature really needs that file, add it to `modules` with a spec change (`/sdd spec PRODUCTS add pyproject.toml to modules`), validate again, then implement. A file can be listed in `modules`, not only a folder.
- If it is a dependency, add it yourself (`uv add ...`), commit, and say in the spec that it is already there.
- Otherwise, run the command again; the model may stay within the paths next time.

### `existing rule IDs must stay`

```
rejected: existing rule IDs must stay (never renumber, remove or reuse): missing PRODUCTS-3
nothing was written
what to do: the proposal was not used; run /sdd spec PRODUCTS drop the delete endpoint again, or change the request
next: /sdd spec PRODUCTS <change>
```

A spec change must keep every rule id. Rule ids are cited in tests and decisions, so a removed rule keeps its line:

```markdown
- PRODUCTS-3 (withdrawn) deletion moved to V2
```

Ask for that form in your change, for example `/sdd spec PRODUCTS withdraw PRODUCTS-3 (deletion moved to V2)`. A new rule takes the next free number. A withdrawn rule can never come back; write a new rule instead.

### `specs/decisions.md` must only get new entries

```
rejected: send new decision entries in a === DECISIONS === block, not the whole specs/decisions.md
nothing was written
what to do: the proposal was not used; run /sdd roadmap add pagination in V2 again, or change the request
next: /sdd roadmap <input>
```

or, when the model also changed existing text:

```
rejected: specs/decisions.md may not change existing text; send new decision entries in a === DECISIONS === block
line 5 on disk: - D-002 2026-12-13 V1 is a products REST API ...
line 5 proposed: - D-002 2026-12-13 V1 is a products API ...
nothing was written
...
```

The model returned the whole `specs/decisions.md` instead of new entries. The tool adds decision lines itself (with id and date), so existing lines never change. Run the command again. If the same model keeps doing it, use another model for `roadmap` or `spec`. Older versions of the tool printed `specs/decisions.md may only get new lines appended` for the same problem.

### `feature ... is already implemented`, and how to change an implemented spec

```
/sdd implement SETUP
SETUP is already implemented. Change the spec first with /sdd spec SETUP <change>, then /sdd spec-validate SETUP
next: /sdd spec SETUP <change>
```

An `implemented` feature cannot be implemented again directly. To change it:

1. `/sdd spec SETUP add GET /version returning {"version": "0.1.0"}`: the first word is the id, exactly as in the index (case-sensitive), followed by the change. Every spec change resets the feature to `draft`, even a small one.
2. `/sdd spec-validate SETUP` → `ready`.
3. `/sdd implement SETUP`, run the tests, commit.
4. `/sdd spec-review SETUP` → `implemented`.

`/sdd spec setup add ...` (lowercase) is not the id: it creates a new feature instead.

### Uncommitted changes under the feature's modules

```
uncommitted changes under the feature's modules; commit or stash them first:
  app/main.py
next: git status
```

Commit or stash, then run `/sdd implement` again. If a file changes while the model runs, the proposal is rejected for the same reason and nothing is written.

### A `fail` verdict whose reasons scroll off the screen

The summary sits at the bottom of the run, just above the prompt, but the model's explanation above it can be long.

- `PgUp` / `PgDn` or the mouse wheel scroll the output. A line above the input box says when newer output is below.
- `open` at the approval prompt, or `/sdd last` after the run, opens the whole answer, the diff and the summary in `$VISUAL` or `$EDITOR`. Nothing you change there is used.

### Other messages

| Message | What to do |
|---|---|
| `this project is not initialized: specs/index.md does not exist. Run /sdd init first` | start agent-factory from the project folder, or run `/sdd init` |
| `unknown feature id "products". Known ids: SETUP, PRODUCTS` | ids are case-sensitive; use the id from `specs/index.md` |
| `PRODUCTS has status "draft": only a ready feature can be implemented. Run /sdd spec-validate PRODUCTS` | validate first |
| `/sdd implement cannot run: it uses /code, which is not usable: ...` | assign a model to `/code` in `strategies.json`, or map `implement` to another command, then `/refresh` |
| `the context is ... KB, over the 400 KB limit; nothing was sent. Largest files: ...` | make `modules` narrower, or add generated files to `.gitignore` |
| `rejected: could not read the proposal: ...` | the answer was not in the file format; run again or use another model |
| `no VERDICT marker found; counted as fail` | the model forgot the last line; run again |
| `/sdd ... is already running or waiting for approval; finish it first` | answer the waiting prompt (`yes` or `no`) first |

## 7. Tips for writing good specs

- **One behavior per rule.** "`GET /products/{id}` MUST return 404 when the id does not exist" is one rule. "Products can be managed" is not a rule.
- **Testable acceptance criteria.** Say what a test does and what it sees: a request, a status code, a body. Each rule needs at least one criterion.
- **`modules` lists every path the feature writes.** `implement` writes nowhere else, and `spec-review` reads nothing else. If a feature changes `app/main.py`, `app` (or `app/main.py`) must be in its `modules`, even if another feature created it.
- **No rule about files outside `modules`.** `spec-review` sees only those files, so it cannot check a rule about `pyproject.toml`, a README or a running database. Reword the rule so it is about code under `modules`, add the path to `modules`, or move it to "Out of scope". `spec-validate` asks the model to flag such rules, but it may miss some.
- **Say what the user does.** Dependencies, environment variables and services are your steps. Put them in "Out of scope" or the goal, not in rules.
- **Keep features small.** A smaller feature gives a smaller prompt and a shorter answer, which small models finish more often.
- **Give the id in your request** (`Feature PRODUCTS, depends on SETUP`), so you do not have to guess it later.
- **Commit after every step that worked.** Then `git diff` always shows only the last step.

## 8. Cheat sheet

| Step | Command | Writes | Asks first | Feature status after |
|---|---|---|---|---|
| 1 | `/sdd init` | `AGENTS.md`, `specs/` skeleton | yes (`yes`/`no`) | none yet |
| 2 | `/sdd roadmap <input>` | `specs/roadmap.md`, new lines in `specs/decisions.md` | yes | unchanged |
| 3 | `/sdd spec <input>` | one new feature file, `specs/index.md` | yes | `draft` |
| 4 | `/sdd spec-validate <id>` | pass: status only; fail: corrected spec | yes | pass: `ready`; fail: `draft` |
| 5 | `/sdd implement <id>` (needs `ready`) | files under `modules` | **no**: review with git | `ready` |
| 6 | you: `uv run pytest`, `git commit` | | | `ready` |
| 7 | `/sdd spec-review <id>` (needs `ready` or `implemented`) | pass: status only; fail: nothing | yes | pass: `implemented`; fail: unchanged |
| 8 | you: `git commit` | | | `implemented` |
| any | `/sdd spec <id> <change>` | the feature file, `specs/index.md`, new decision lines | yes | `draft` |
| any | `/sdd review` | nothing | no | unchanged |
| any | `/sdd <check> <id> status` | nothing, no model call | no | unchanged |
| any | `/sdd last` | nothing, no model call | no | unchanged |

A status changes only when you answer `yes` to the proposal that follows a pass. The tool sets it in both the feature file and `specs/index.md`.

## 9. The finished project

After both features, the project looks like this (your file names may differ slightly):

```
products-api/
├── .env                     # not committed
├── .gitignore
├── AGENTS.md
├── pyproject.toml
├── uv.lock
├── app/
│   ├── __init__.py
│   ├── db.py
│   └── main.py
├── specs/
│   ├── index.md
│   ├── roadmap.md
│   ├── decisions.md
│   ├── common/
│   │   ├── architecture.md
│   │   ├── conventions.md
│   │   └── project.md
│   ├── features/
│   │   ├── products.md
│   │   └── setup.md
│   └── templates/
│       ├── change.md
│       ├── feature.md
│       └── roadmap.md
└── tests/
    ├── __init__.py
    ├── conftest.py
    ├── test_health.py
    └── test_products.py
```

`specs/index.md`:

```markdown
| ID | File | Status | Version | depends_on | Modules |
|---|---|---|---|---|---|
| SETUP | features/setup.md | implemented | V1 | none | app, tests |
| PRODUCTS | features/products.md | implemented | V1 | SETUP | app, tests |
```

`specs/features/products.md`:

```markdown
---
id: PRODUCTS
status: implemented
version: V1
depends_on: [SETUP]
modules: [app, tests]
---
# Products

Goal: create, list, read and delete products stored in PostgreSQL.

## Rules

- PRODUCTS-1 `POST /products` with a valid `name` and `price` MUST store the product and return 201 with `id`, `name` and `price`.
- PRODUCTS-2 `POST /products` with an empty `name` or a negative `price` MUST return 422.
- PRODUCTS-3 `GET /products` MUST return 200 with every stored product.
- PRODUCTS-4 `GET /products/{id}` MUST return 200 with the product, or 404 when it does not exist.
- PRODUCTS-5 `DELETE /products/{id}` MUST return 204 and remove the product, or 404 when it does not exist.
- PRODUCTS-6 Routes MUST get the store through the FastAPI dependency `get_store` in `app/db.py`.
- PRODUCTS-7 `app/db.py` MUST read `DATABASE_URL` and create the `products` table at startup when it does not exist.

## Out of scope

Updates, pagination, authentication. Starting PostgreSQL and setting `DATABASE_URL` (done by the user).

## Acceptance criteria

- AC1 (PRODUCTS-1, PRODUCTS-3): after a POST of `{"name": "pen", "price": 1.5}`, `GET /products` returns a list holding it.
- AC2 (PRODUCTS-2): a POST with `"name": ""` or `"price": -1` returns 422.
- AC3 (PRODUCTS-4, PRODUCTS-5): `GET` and `DELETE` on an unknown id return 404; `DELETE` on a known id returns 204, then `GET` returns 404.
- AC4 (PRODUCTS-6): tests override `get_store` with an in-memory store and run without a database.
- AC5 (PRODUCTS-7): `app/db.py` runs `CREATE TABLE IF NOT EXISTS products` in its startup function.

## Open questions

None.
```

`app/main.py`:

```python
from contextlib import asynccontextmanager

from fastapi import Depends, FastAPI, HTTPException, Response
from pydantic import BaseModel, Field

from app.db import Store, get_store, init_db


@asynccontextmanager
async def lifespan(app: FastAPI):
    init_db()
    yield


app = FastAPI(lifespan=lifespan)


class ProductIn(BaseModel):
    name: str = Field(min_length=1)
    price: float = Field(ge=0)


@app.get("/health")
def health() -> dict[str, str]:
    return {"status": "ok"}


@app.post("/products", status_code=201)
def create_product(body: ProductIn, store: Store = Depends(get_store)) -> dict:
    return store.create(body.name, body.price)


@app.get("/products")
def list_products(store: Store = Depends(get_store)) -> list[dict]:
    return store.list()


@app.get("/products/{product_id}")
def get_product(product_id: int, store: Store = Depends(get_store)) -> dict:
    product = store.get(product_id)
    if product is None:
        raise HTTPException(status_code=404, detail="product not found")
    return product


@app.delete("/products/{product_id}", status_code=204)
def delete_product(product_id: int, store: Store = Depends(get_store)) -> Response:
    if not store.delete(product_id):
        raise HTTPException(status_code=404, detail="product not found")
    return Response(status_code=204)
```

`app/db.py`:

```python
import os
from typing import Protocol

import psycopg
from psycopg.rows import dict_row


class Store(Protocol):
    def create(self, name: str, price: float) -> dict: ...
    def list(self) -> list[dict]: ...
    def get(self, product_id: int) -> dict | None: ...
    def delete(self, product_id: int) -> bool: ...


def _connect() -> psycopg.Connection:
    return psycopg.connect(os.environ["DATABASE_URL"], row_factory=dict_row, autocommit=True)


def init_db() -> None:
    if "DATABASE_URL" not in os.environ:
        return
    with _connect() as conn:
        conn.execute(
            "CREATE TABLE IF NOT EXISTS products ("
            "id SERIAL PRIMARY KEY, name TEXT NOT NULL, price DOUBLE PRECISION NOT NULL)"
        )


class PostgresStore:
    def create(self, name: str, price: float) -> dict:
        with _connect() as conn:
            return conn.execute(
                "INSERT INTO products (name, price) VALUES (%s, %s) RETURNING id, name, price",
                (name, price),
            ).fetchone()

    def list(self) -> list[dict]:
        with _connect() as conn:
            return conn.execute("SELECT id, name, price FROM products ORDER BY id").fetchall()

    def get(self, product_id: int) -> dict | None:
        with _connect() as conn:
            return conn.execute(
                "SELECT id, name, price FROM products WHERE id = %s", (product_id,)
            ).fetchone()

    def delete(self, product_id: int) -> bool:
        with _connect() as conn:
            return conn.execute("DELETE FROM products WHERE id = %s", (product_id,)).rowcount > 0


def get_store() -> Store:
    return PostgresStore()
```

`tests/conftest.py`:

```python
import pytest
from fastapi.testclient import TestClient

from app.db import get_store
from app.main import app


class MemoryStore:
    def __init__(self) -> None:
        self.items: dict[int, dict] = {}
        self.next_id = 1

    def create(self, name: str, price: float) -> dict:
        item = {"id": self.next_id, "name": name, "price": price}
        self.items[self.next_id] = item
        self.next_id += 1
        return item

    def list(self) -> list[dict]:
        return list(self.items.values())

    def get(self, product_id: int) -> dict | None:
        return self.items.get(product_id)

    def delete(self, product_id: int) -> bool:
        return self.items.pop(product_id, None) is not None


@pytest.fixture
def client():
    store = MemoryStore()
    app.dependency_overrides[get_store] = lambda: store
    with TestClient(app) as c:
        yield c
    app.dependency_overrides.clear()
```

`tests/test_products.py` (excerpt):

```python
def test_products_1_create(client):
    r = client.post("/products", json={"name": "pen", "price": 1.5})
    assert r.status_code == 201
    assert r.json() == {"id": 1, "name": "pen", "price": 1.5}


def test_products_2_invalid(client):
    assert client.post("/products", json={"name": "", "price": 1}).status_code == 422
    assert client.post("/products", json={"name": "pen", "price": -1}).status_code == 422


def test_products_4_get_missing(client):
    assert client.get("/products/42").status_code == 404


def test_products_5_delete(client):
    created = client.post("/products", json={"name": "pen", "price": 1.5}).json()
    assert client.delete(f"/products/{created['id']}").status_code == 204
    assert client.get(f"/products/{created['id']}").status_code == 404
```

The model writes its own version of these files. Yours will differ, but it should pass the same checks: `uv run pytest` passes without a database, and `/sdd spec-review` passes for both features.
