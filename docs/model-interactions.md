# How agent-factory talks to models

These diagrams follow a request from the prompt to the provider and back. They describe the current behavior; the rules behind it are in [`specs/`](../specs/index.md).

## 1. Overview

Routing only returns model ids and never touches provider code. Execution asks the provider registry for the adapter of the model's provider, and the adapter makes the HTTP call.

```mermaid
flowchart TD
    user([You]) -->|"input line"| cli["CLI screen<br/>internal/cli"]
    cli --> routing["Routing<br/>internal/app/routing"]
    routing -->|"refused: message only"| cli
    routing -->|"model ids + prompt"| exec["Execution<br/>internal/app/execution"]
    exec -->|"adapter for the provider?"| registry["Provider registry<br/>internal/infra/providers"]
    registry --> anthropic["anthropic adapter"]
    registry --> openai["openai adapter"]
    registry --> ollama["ollama adapter"]
    anthropic -->|"POST /v1/messages"| aapi[("Anthropic Messages API")]
    openai -->|"POST /chat/completions"| oapi[("OpenAI-compatible server")]
    ollama -->|"POST /api/chat"| lapi[("Ollama")]

    models[/"models.json<br/>providers, keys, models"/] -->|"startup, /refresh"| config["Active configuration"]
    strategies[/"strategies.json<br/>command to model"/] -->|"startup, /refresh"| config
    config -.-> routing
    config -.->|"builds the adapters"| registry
    exec -->|"one record per attempt"| history[/"history.jsonl<br/>no prompt or answer text"/]
```

`models.json` and `strategies.json` are yours and the tool never writes them. `history.jsonl` is written by the tool and never influences routing.

## 2. One request

A request such as `/code write a Go function that reverses a string`, without failover.

```mermaid
sequenceDiagram
    actor U as You
    participant C as CLI
    participant R as Routing
    participant E as Execution
    participant A as Adapter
    participant P as Provider API
    participant H as history.jsonl

    U->>C: /code write a Go function...
    C->>R: route the line
    alt refused: no command, unknown, disabled, unassigned or unusable command, or empty prompt
        R-->>C: reason
        C-->>U: message (no model call, no history record)
    else routed
        R-->>C: model id and prompt without the command
        C->>E: execute
        E->>A: stream (model, prompt)
        A->>P: HTTP POST with the prompt as one user message
        P-->>A: response headers
        A-->>E: rate-limit values, if any (kept in memory for /usage)
        alt success
            loop streamed answer
                P-->>A: text piece
                A-->>E: chunk
                E-->>C: chunk
                C-->>U: text appears
            end
            P-->>A: end of stream and token counts
            A-->>E: response and usage
            E-->>U: model, input, output and total tokens
            E->>H: record (success)
        else error or Ctrl+C
            A-->>E: normalized error
            E-->>U: error (auth, model_unavailable, provider_failure or interrupted)
            E->>H: record (error or interrupted)
        end
    end
```

No conversation context is sent: each request is independent. A token count the provider does not give is shown as `unavailable`. An error can also arrive after part of the answer has been shown; that text stays on screen.

## 3. Rate limits and failover

Failover is opt-in per command in `strategies.json`:

```json
"/code": { "enabled": true, "failover": true, "maxWaitSeconds": 30, "models": ["provider-a/model", "provider-b/model"] }
```

Without `"failover": true`, only the first listed model is called, once, with no wait and no switch.

```mermaid
flowchart TD
    start(["Routed request, failover on"]) --> first["Take the first listed model"]
    first --> call["Attempt on this model<br/>(one history record)"]
    call --> passable{"HTTP 429, HTTP 5xx, timeout,<br/>unreachable or broken stream,<br/>and no answer text received?"}
    passable -->|"no: success, auth, unknown model,<br/>other HTTP error, output limit,<br/>cancel, or text already shown"| done(["Request ends with this outcome"])
    passable -->|yes| limited{"429 with a readable Retry-After,<br/>maxWaitSeconds above 0,<br/>remaining wait within it,<br/>and not yet retried?"}
    limited -->|yes| wait["Show the wait, then wait<br/>(Ctrl+C: interrupted, no more calls)"]
    wait --> call
    limited -->|no| more{"Another model listed?"}
    more -->|yes| switch["Show the switch<br/>take the next model"]
    switch --> call
    more -->|no| failed(["All failed: each model is listed<br/>with its reason (two models or more)"])
```

- Each model gets one attempt, plus at most one retry after a rate-limit wait.
- The wait is what is left of `Retry-After`, counted from when the response headers arrived. `maxWaitSeconds` is 0 to 300, default 30.
- Every listed provider may receive your prompt and, for `/sdd`, your file context.
- One retry exists without failover: `/sdd spec-validate <id> auto` retries a part once, on the same model, after a broken stream or a timeout.

## 4. Other provider calls

These calls send no prompt and are not model runs.

```mermaid
flowchart TD
    subgraph meta ["Model metadata"]
        trigger(["Startup when models-metadata.json is absent,<br/>or /refresh"]) --> gen["Metadata service"]
        gen -->|"anthropic: GET /v1/models/{model}"| mapi[("Provider APIs")]
        gen -->|"openai: GET /models"| mapi
        gen -->|"ollama: POST /api/show"| mapi
        gen --> file[/"models-metadata.json"/]
    end

    subgraph use ["Usage"]
        cmd(["/usage"]) --> svc["Usage service"]
        hist[/"history.jsonl"/] --> svc
        memory["Rate-limit values from past runs<br/>(memory only)"] --> svc
        svc -->|"GET usage.path, only for providers<br/>with a usage block"| uapi[("Usage endpoints")]
        svc --> table(["Tables on screen"])
    end
```

- A metadata fetch that fails gives a warning and keeps the last known values. Values you set in `models.json` win over the provider's.
- Usage endpoints are called only by `/usage`: one `GET` per provider, at the root of the `baseUrl` host, with no redirect or retry. Nothing they return is stored or changes a request.

## 5. `/sdd` runs

`/sdd` builds a prompt from a built-in instruction and project files, resolves a model through the same routing rules (`/code` for `implement`, `/reason` for the others, unless the `sdd` object in `strategies.json` says otherwise), and runs it through the same execution path. Failover applies to these runs too.

```mermaid
flowchart TD
    cmd(["/sdd subcommand"]) --> check{"Arguments, project, feature status<br/>and model usable?<br/>implement: modules clean in git?"}
    check -->|no| refuse(["Refused: no model call"])
    check -->|yes| build["Build the prompt: instruction + labeled files<br/>(.gitignore'd and binary files are never sent)"]
    build --> size{"Over 400 KB?"}
    size -->|yes| refuse
    size -->|no| run["Model run through Execution<br/>history record with the sdd subcommand"]
    run -->|"error or cancel"| nothing(["Nothing written"])
    run -->|plan, review| shown(["Answer shown, nothing written"])
    run -->|implement| checks{"Proposal passes the path<br/>and git checks?"}
    checks -->|no| nothing
    checks -->|yes| direct(["Files written directly, no approval<br/>review with git diff"])
    run -->|"roadmap, spec, spec-staged,<br/>spec-validate, spec-review"| proposal{"A valid change<br/>to propose?"}
    proposal -->|no| nothing
    proposal -->|yes| approve{"You answer"}
    approve -->|yes| write(["Files written atomically"])
    approve -->|no| nothing
    approve -->|redo| build
```

- `implement` writes without asking. It refuses to start if files under the feature's `modules` have uncommitted changes. Outside a git repository it writes with a warning.
- The approval prompt also accepts `edit`, `show` and `open`. `redo` is not offered for `spec-staged` or for a status change from partial runs. If a target file changed in the meantime, nothing is written.
- `spec-staged` and `spec-validate <id> auto` make several model runs, one per step or part, one after the other. With `sddMaxParallel` 2 or 3, the parts of `spec-validate <id> auto` run at the same time and, with failover, start at different places in the model list.
- `/sdd`, `/sdd init`, `/sdd last`, `status` and `spec-staged reset` call no model.
