---
id: build-tasks
title: Build a spec in small tasks
status: approved
depends_on: [write-spec]
---
# Build a spec in small tasks

## Goal

You split an approved spec into small tasks and have the model build them one at a time. You read every change before it touches your project, and you can always see which requirements are built.

## Requirements

### Tasks

- R1 From an approved spec, the connected model MUST draft an ordered list of tasks, numbered T1, T2, …, each with a title, what to do, and the requirements it covers. A spec that is not approved cannot be split or built.
- R2 The app MUST say which requirements no task covers.
- R3 The tasks MUST be editable by hand as text, or by asking for a change in plain words. A change by the model MUST NOT alter or drop a task that is done.
- R4 The tasks MUST be saved in `specs/<id>/tasks.md` only when you choose Save, and never over a file that changed on disk since it was opened.
- R5 When the spec changed after its tasks were saved, the app MUST say so.

### Building

- R6 For one task, the model MUST be given the spec, the tasks and the project's files, and MUST answer with the files to create, change or delete. When the files do not fit in the model's context, the model first picks the ones it needs from the list of names. The app shows which files were sent.
- R7 Files ignored by git, files that usually hold secrets (such as `.env` and private keys), binary files and very large files MUST NOT be sent.
- R8 The proposed changes MUST be shown file by file, with added and removed lines, before anything is written. Accept writes them all and marks the task done. Discard writes nothing.
- R9 Before accepting, you can say what is wrong and get a new proposal that starts from the current one. After accepting, you can do the same to correct the task.
- R10 Accept MUST write nothing at all if one of the files changed on disk since the proposal was made.
- R11 The model MUST NOT be able to touch anything outside the project, `.git`, the `specs` folder, or files that usually hold secrets, through any path or link.
- R12 An answer that cannot be applied MUST be sent back to the model once with the reason. If it fails again, the app says why and nothing is written. A file the model has not seen MUST NOT be replaced.
- R13 A proposal that is not accepted yet MUST survive leaving the page.

## Out of scope

- Running the project or its tests: that is the next feature. Until then, run them yourself and paste the error as what is wrong.
- Accepting only some of the files of a proposal.
- Building several tasks in one go.
- Committing to git.
