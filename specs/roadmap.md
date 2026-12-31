# Roadmap

agent-factory is one local app for spec-driven development: write a spec, build it in small tasks, verify every requirement. It works with any model, hosted or on your own computer. Open-source models running locally, for example with colibri, are how it is tested at no cost.

Features are built one at a time, in this order. Each has a folder in `specs/` with its spec before any code is written.

| # | Feature | What you can do when it is done | State |
|---|---|---|---|
| 1 | [connect-model](connect-model/spec.md) | Open the app in the browser, connect any model, send it a message | built |
| 2 | [write-spec](write-spec/spec.md) | Describe a feature, get a spec with numbered requirements, edit and approve it | built |
| 3 | [build-tasks](build-tasks/spec.md) | Split a spec into small tasks, build them one by one, review each diff before it is written | built |
| 4 | [run-checks](run-checks/spec.md) | Run the project's own install, build and test commands, send a failure back to the model | built |
| 5 | [verify](verify/spec.md) | Check the code against each requirement and see what is not met | built |
| 6 | [git-changes](git-changes/spec.md) | Review what changed, undo a task, keep each task as one commit | built |
| 7 | [guide-description](guide-description/spec.md) | Answer a few questions about your idea instead of writing the first description alone | built |

## Principles

1. Nothing is written to your project before you have seen it.
2. One small request at a time, so that small models can keep up and large ones cost less.
3. The app itself runs on your computer: no account, no telemetry. Only the model you connect gets your messages.
4. Any model works, through an OpenAI-compatible API or the Anthropic API. No feature depends on one model or provider.

## History

Versions 1 and 2 were a terminal app in Go. Version 3 starts from zero; the old code is in the git history before this change.
