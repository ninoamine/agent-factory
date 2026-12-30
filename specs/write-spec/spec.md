---
id: write-spec
title: Write a spec
status: approved
depends_on: [connect-model]
---
# Write a spec

## Goal

You describe a feature in your own words and get a spec you can trust: numbered requirements you can check one by one, with every doubt written down as a question instead of a guess. You correct it, by hand or by asking, and approve it.

## Requirements

- R1 The app MUST list the specs of the project, which are the files `specs/<id>/spec.md`, each with its title, its state (draft or approved, then [implemented and done](../verify/spec.md)) and its number of requirements. A file that cannot be read as a spec is listed with the reason.
- R2 From a description in plain words, the connected model MUST draft a spec with a title, a goal, numbered requirements (R1, R2, …), what is out of scope, and open questions. The text appears as it is written, and Stop ends it.
- R3 The spec MUST be written in the language of the description.
- R4 The model MUST be given the description, the project's README and the titles of its other specs, and nothing else. The app says so before anything is sent.
- R5 Each open question MUST have a place to answer it. The answers, and any other change asked for in plain words, are sent to the model, which returns the whole spec changed. An answer whose question comes back unchanged stays filled in.
- R6 After such a change, the app MUST show which requirements are new, changed or removed, and which other parts changed, and MUST offer to undo it. A requirement that stays keeps its number, and a new one is numbered after the highest.
- R7 The spec MUST be editable by hand as text.
- R8 Nothing MUST be written to the project before you choose Save draft or Approve. Work that is not saved survives leaving the page or closing the browser.
- R9 A spec MUST NOT be approved while it has no title, goal or requirement, a requirement without a number, a number used twice, or an open question. The app says what is missing.
- R10 A change to an approved spec MUST make it a draft again.
- R11 Saving MUST NOT overwrite a file that changed on disk since it was opened, and MUST keep the header fields the app does not know. Only files under the project's own `specs` folder are read or written.
- R12 An answer that is not a spec MUST be reported as such, with the answer still readable, and MUST NOT replace the current spec.

## Out of scope

- Reading the project's code to write the spec.
- Deleting or renaming a spec in the app.
- Splitting a spec into tasks: that is the next feature.
