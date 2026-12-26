# Roadmap

agent-factory is one local app for spec-driven development: write a spec, build it in small tasks, verify every requirement. It has to be fully usable, and testable, with a free model running on your own computer.

Features are built one at a time, in this order. Each has a folder in `specs/` with its spec before any code is written.

| # | Feature | What you can do when it is done | State |
|---|---|---|---|
| 1 | [connect-model](connect-model/spec.md) | Open the app in the browser, connect a local model, send it a message | built |
| 2 | write-spec | Describe a feature, get a spec with numbered requirements, edit and approve it | next |
| 3 | build-tasks | Split a spec into small tasks, build them one by one, review each diff before it is written | later |
| 4 | run-checks | Run the project's own test command, send a failure back to the model | later |
| 5 | verify | Check the code against each requirement and see what is not met | later |
| 6 | git-changes | Review and commit the changes from the app | later |

## Principles

1. Nothing is written to your project before you have seen it.
2. One small request at a time, because small local models lose track of long ones.
3. Local first: no account, no telemetry, no hosted part.
4. Any server with an OpenAI-compatible API works. No feature depends on one model or provider.

## History

Versions 1 and 2 were a terminal app in Go. Version 3 starts from zero; the old code is in the git history before this change.
