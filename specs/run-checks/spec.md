---
id: run-checks
title: Run the project's checks
status: approved
depends_on: [build-tasks]
---
# Run the project's checks

## Goal

After you accept a task, you run your project's own install, build and test commands from its page. When one fails, the model gets the part of the output that matters and proposes a correction, so you no longer copy errors by hand.

## Requirements

### Running

- R1 The commands MUST be free text, one per line, run in the project folder in that order. The run stops at the first one that fails, and the app names it.
- R2 The app MUST remember the commands for each project outside the project, so that neither a downloaded project nor the model can set them. The model MUST NOT start or change a command: only you do.
- R3 The commands MUST see the files as they are on disk, including accepted changes that are not committed.
- R4 The output MUST appear while a command runs, without terminal codes. A very long output keeps its start and its end, and says that lines were left out.
- R5 Stop, or closing or reloading the browser page or the app, MUST end the commands and everything they started. They go on while you open another page of the app. Only one run at a time.
- R6 The result MUST survive a reload. It is dropped when new changes are accepted, because it no longer describes the files.

### Correcting

- R7 After a failure, "Correct the task" MUST send the model the failed command and its output, with or without a note from you. You see that text first and can edit it.
- R8 A long output MUST be cut to the lines that explain the failure, wherever they are, not only the last ones.
- R9 The correction is a proposal like any other: nothing is written before Accept. Changing that proposal still gives the model the failure.
- R10 When the failure cannot be fixed in the project's files, such as a missing `.env` or a service that is not running, the model MUST be able to say so. The app shows what you have to do, and proposes no change.
- R13 When the shell does not find the program a command names, the app MUST say so and how to put it right, and not offer it to the model as a failure of the code.

### Tasks that can be checked

- R11 When a spec is split, the first task of a new project MUST set it up so that its tests can run, and a service the tests need, such as a database, MUST come no later than the first test that uses it.
- R12 The model MUST be told the commands you use when it builds a task, so that its files work with them.

## Out of scope

- Correcting and running again in a loop without you.
- Guessing the commands.
- Commands that ask questions while they run.
- Committing. A tool that only sees committed code needs a commit as its first command.
