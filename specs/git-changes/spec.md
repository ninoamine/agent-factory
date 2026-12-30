---
id: git-changes
title: Review, undo and commit changes
status: approved
depends_on: [build-tasks, run-checks]
---
# Review, undo and commit changes

## Goal

You see what changed in your project since the last commit, undo a task you do not want, and keep each finished task as one clean commit, without leaving the app.

## Requirements

### See

- R1 The Changes page MUST show the current branch, the last commit, and each file that differs from it, with added and removed lines. Files git ignores are left out.
- R2 Checks may commit to do their work. A commit that a run of the checks made on the current branch, with a message from the check commands, is temporary. The page MUST list these commits and show the changes since the last commit that is not temporary.
- R3 Without a git repository, on no branch, or in the middle of a merge or a rebase, the app MUST say so and offer no commit.

### Undo

- R4 A finished task MUST offer an undo that puts back its files as they were before the task, corrections included. You see the changes first, and nothing is written before you accept them. The task is then to do again.
- R5 Undo MUST keep what you or a later task changed in the same files. When that cannot be told apart, or a file changed after you were shown the undo, nothing at all is written and the app names the file.
- R6 Undo MUST NOT touch any commit.
- R7 What undo needs is kept outside the project. A task built before this feature cannot be undone, and the app says so.

### Commit

- R8 When the checks of a task pass, the app MUST offer to commit it, with the message "T1: <title>", which you can change. The files the task changed and those of its spec are selected. The others are shown and not selected.
- R9 The commit MUST hold the selected files as you were shown them, and no others. If something changed in the meantime, nothing is committed.
- R10 The temporary commits are combined into the new commit. Their changes in files that are not selected MUST stay in your files, uncommitted.
- R11 The app MUST NOT rewrite a commit that is on a remote, a merge, or a commit that is not temporary.
- R12 A new file that usually holds secrets, such as `.env`, MUST NOT be committed from the app.
- R13 The project's own git hooks and settings MUST apply. When git refuses the commit, the app shows its reason, and the branch is where it was.
- R14 The app commits only when you choose Commit, and never pushes.

## Out of scope

- Push, pull, branches and pull requests.
- Committing some lines of a file.
- Building, checking and correcting on its own.
