---
id: verify
title: Verify the code against the spec
status: approved
depends_on: [build-tasks, run-checks]
---
# Verify the code against the spec

## Goal

Tests that pass say that the code does what the tests expect. You also want to know whether it does what the spec says. The model reads the code against each requirement, shows the lines that prove its answer, and you go from an unmet requirement straight to its correction.

## Requirements

### Verdicts

- R1 For each requirement, the model MUST answer whether it is met, not met, or cannot be told from the code, with a short reason and what is missing.
- R2 Each requirement MUST be judged on its own, in its own request, and shown as soon as it is judged. Stop keeps the verdicts already given.
- R3 The model MUST quote the lines that prove a verdict. The app looks each quote up in the files and shows it with its file and line number. A quote that is not there is not shown.
- R4 "Met" without a single quote found in the files MUST become "cannot tell". "Met" while the model lists something missing MUST become "not met". A line that only says that nothing is missing, such as "no: none found", is not something missing.
- R5 The app MUST say when no test was quoted for a requirement that is met.
- R6 An answer that cannot be read is asked for once more. If that fails too, it counts as "cannot tell" and MUST NOT stop the others. The same goes for an answer that does not end, which is cut off, for one that gives two different verdicts, and for "not met" from a model that also says that nothing is missing. A model that cannot be reached does stop them.

### Which requirements

- R7 Verifying the spec MUST skip the requirements that still wait for a task, and name that task. Any single requirement can be verified at any time.
- R8 Verdicts MUST survive a reload. When the text of a requirement changed, its verdict is dropped. When the project's files changed since, the app says that the verdict is older than the code.

### Going on

- R9 From a requirement that is not met, one click MUST lead to the task that built it, with the reason filled in for the model. When no finished task covers it, it leads to the list of tasks, with the change to ask for filled in. Nothing is sent before you say so.
- R10 Verifying MUST NOT change any file of the project, except the status in the header of the spec.
- R11 The app MUST say that the model reads the code and does not run it. The files it gets follow the rules of build-tasks.

### Status of a spec

- R12 An approved spec MUST show as Implemented once all its tasks are done, and as Done once every requirement is met too. It falls back by itself: with a task that is undone, a new task, a changed spec, or a changed requirement.
- R16 The `status` in the header of `spec.md` MUST be the one the app shows: `draft`, `approved`, `implemented` or `done`. It is written when it changes, and nothing else in the file is. A file that is behind, such as one from an earlier version, is brought up to date when the app shows it. A spec whose file says `done` shows as Done in every browser and every clone, until something makes it fall back.
- R13 On a verdict that is not "met", you MUST be able to mark the requirement as met yourself. The page shows that you did, and verifying again replaces it.
- R14 When a correction of a task is accepted, or a task is undone, the verdicts of the requirements it covers MUST no longer count until they are verified again. Changes elsewhere in the project mark a verdict as older, but do not take Done away: the next feature would undo every earlier one.
- R15 Verify belongs to the spec, not to a task: it MUST be offered on the page of the spec once a task is done, and in the list of specs once all are. After the last task, the app leads back to the spec.

## Out of scope

- Proof. A model can be wrong, so the quotes are there for you to judge.
- Running the checks: that is run-checks.
- Requirements that only show in use, such as speed or looks, beyond "cannot tell".
