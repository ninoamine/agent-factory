# Spec index

Status: `draft` (not ready to implement) | `ready` | `implemented`. Version: see `roadmap.md`.

| ID | File | Status | Version | depends_on | Modules |
|---|---|---|---|---|---|
| CFG | features/config-loading.md | implemented | V1 (limited wait and failover, issue #65, D-072) (+usage, issue #66, D-073) (+usage endpoints, issue #67, D-074) (+parallel parts, issue #68, D-075) | none | internal/app/configuration, internal/infra/storage |
| META | features/metadata.md | implemented | V1 | CFG | internal/app/metadata, internal/infra/providers |
| STRAT | features/strategy-suggestion.md | implemented | V1 | CFG, META | internal/app/strategies |
| ROUTE | features/routing.md | implemented | V1 (limited wait and failover, issue #65, D-072) (+usage, issue #66, D-073) (+parallel parts, issue #68, D-075) | CFG | internal/app/routing, internal/domain |
| EXEC | features/execution.md | implemented | V1 (+V2 EXEC-13, issues #50, #51) (limited wait and failover, issue #65, D-072) (+usage, issue #66, D-073) (+parallel parts, issue #68, D-075) | ROUTE | internal/app/execution, internal/infra/providers |
| HIST | features/history.md | implemented | V1 (limited wait and failover, issue #65, D-072) (+parallel parts, issue #68, D-075) | EXEC | internal/app/history, internal/infra/storage |
| REFRESH | features/refresh.md | implemented | V1 (+REFRESH-11, issue #67, D-074) | CFG, META | internal/app/configuration, internal/cli, cmd/agent-factory |
| TUI | features/tui.md | implemented | V1 (+V2 amendments TUI-29..83; TUI-78..82, issue #26; TUI-83, issue #50) (limited wait and failover, issue #65, D-072) (+usage, issue #66, D-073) (+usage endpoints, issue #67, D-074) (+parallel parts, issue #68, D-075) | all | cmd/agent-factory, internal/cli |
| PROV | features/provider-adapters.md | implemented | V1 (+V2 output-limit stops PROV-39..45, issue #51, D-068) (limited wait and failover, issue #65, D-072) (+usage, issue #66, D-073) (+usage endpoints, issue #67, D-074) | CFG, META, EXEC | internal/infra/providers, internal/app/configuration, cmd/agent-factory |
| USAGE | features/usage.md | implemented | V2 (issue #66, D-073) (+usage endpoints, issue #67, D-074) | CFG, ROUTE, EXEC, HIST, PROV | internal/app/usage, internal/app/execution, internal/app/configuration, internal/infra/providers, internal/domain, internal/cli, cmd/agent-factory |
| SDD | features/sdd-workflow.md | implemented | V2 (+withdrawn and checkable rules SDD-93..100, issue #25; +direct implement writes SDD-101..112, issue #32; +next step, explained results, short diffs and `/sdd last` SDD-113..126, issue #26; +decision entries appended by the tool SDD-127..135, issue #27; +partial results kept after the status write SDD-136..140, issue #45; +rule ids and review paths SDD-141..143, D-063; +corrected spec keeps every rule SDD-144..145, issue #53, D-064; +staged spec-validate SDD-146..158, issue #50, D-065; +renamed files in `review`, issue #54, D-066; +audit follow-ups SDD-159, D-067; +requests too big for the model SDD-160..178, issue #58, D-069; +better `plan` split and short commands SDD-179..183, issue #64, D-070; +audit fixes, D-071) (limited wait and failover, issue #65, D-072) (+parallel parts, issue #68, D-075) | CFG, ROUTE, EXEC, HIST, TUI | internal/app/sdd, internal/cli, internal/infra/editor, internal/infra/gitcli, internal/infra/storage |

Common (read for every task): `common/project.md`, `common/architecture.md`, `common/conventions.md`. File ownership: `common/config-files.md`.

Suggested implementation order: Go scaffold, spike TUI/provider prototype, CFG, META, ROUTE, EXEC, HIST, STRAT, REFRESH, TUI, PROV.