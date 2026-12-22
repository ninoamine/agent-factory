# Config files

Directory: `$AGENT_FACTORY_HOME` if set, else `~/.agent-factory/`.

| File | Owner | Tool may read | Tool may write |
|---|---|---|---|
| `models.json` | user | yes | NEVER |
| `strategies.json` | user | yes | NEVER |
| `models-metadata.json` | tool | yes | yes, atomically |
| `history.jsonl` | tool | yes | yes (append; atomic rewrite on delete/clear) |

- FILE-1 API keys live only in `models.json` (plain text, V1). Recommend `chmod 600`.
- FILE-2 Atomic write = write temp file in same dir, then rename.
- FILE-3 `models-metadata.json` and `history.jsonl` never contain API keys.

## Illustrative shapes (final schemas decided at implementation, D-009; provider and model fields: PROV-1..9)

`models.json`

```json
{
  "providers": { "provider-a": { "type": "openai", "baseUrl": "https://api.example.com/v1", "apiKey": "sk-..." } },
  "models": [
    { "id": "provider-a/model-x", "provider": "provider-a", "model": "model-x",
      "metadata": { "capabilities": ["code"], "speed": "fast" } }
  ]
}
```

`strategies.json`

```json
{
  "strategy": "capability",
  "commands": {
    "/fast": { "enabled": true, "models": ["provider-a/model-x"] },
    "/code": { "enabled": true, "failover": true, "maxWaitSeconds": 30, "models": ["provider-a/model-x", "provider-b/model-y"] }
  }
}
```

`history.jsonl` (one JSON object per line)

```json
{"id":"...","timestamp":"...","command":"/code","model":"provider-a/model-x","inputTokens":120,"outputTokens":340,"status":"success"}
```

## V2 amendments (implemented with SDD; D-041)

These apply with SDD (V2). The V1 rules above stay unchanged for V1. New IDs never reuse old ones.

- FILE-4 `strategies.json` MAY contain an `sdd` object (D-034). Keys are SDD subcommands that use a model: `roadmap`, `spec`, `spec-validate`, `implement`, `spec-review`, `review`; values are routing commands. Example: `"sdd": { "implement": "/code", "review": "/fast" }`. Still user-owned, never written by the tool.
  `plan` and `spec-staged` are also valid keys (CFG-12).
- FILE-5 Project files (`AGENTS.md`, `specs/**`, and source files under a feature's `modules`) are owned by the user and written only through approved proposals, or by `implement` after its checks (SDD-35, SDD-46, SDD-101..103, D-059). They never contain API keys.
- FILE-6 `history.jsonl` lines MAY carry an `sdd` field (HIST-11).
- FILE-7 A command in `strategies.json` MAY list several models and MAY carry `failover` and `maxWaitSeconds` (CFG-13, CFG-14, D-072). Still user-owned, never written by the tool.
- FILE-8 A model or provider entry in `models.json` MAY carry `limits` (CFG-16, D-073), for example `"limits": [{ "unit": "tokens", "max": 1000000, "windowSeconds": 3600 }]`. Still user-owned, never written by the tool.

- FILE-9 A provider entry in `models.json` MAY carry `usage` (CFG-17..21, D-074), which tells `/usage` where to read the provider's own numbers. Still user-owned, never written by the tool. Example:

  ```json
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
          "requestsUsed": "requests.used",
          "requestsLimit": "requests.limit",
          "resetAt": "reset_at"
        }
      }
    ]
  }
  ```

- FILE-10 `strategies.json` MAY carry `sddMaxParallel` (CFG-22, D-075), for example `"sddMaxParallel": 3` beside `"sdd"`. Still user-owned, never written by the tool.
