---
id: guide-description
title: Get help to describe a feature
status: draft
depends_on: [write-spec]
---
# Get help to describe a feature

## Goal

Someone who has an idea but does not know how to write the first description of a feature gets there by answering a few questions, one at a time, with suggestions to choose from. Someone who knows what to write still writes it directly.

## Requirements

- R1 New spec MUST offer two ways to start: write the description yourself, or be guided. The person can go from one to the other without losing what they typed.
- R2 Guided, the person types their idea in a sentence or two, and the thinking model MUST ask at most 7 questions about that idea, each with up to 4 suggested answers. They cover who needs it and why, what people do, what they see, the rules and limits, what can go wrong, and what to leave out, except what the idea already says.
- R3 The questions and suggestions MUST be in the language of the idea.
- R4 The model MUST be given the idea, the project's README and the titles of its other specs, and nothing else. The app says so before anything is sent.
- R5 One question MUST be shown at a time, with its place among the others. The person can choose several suggestions, answer in their own words, do both, skip the question, or go back.
- R6 After the last question, the app MUST show a description made only of the idea, the questions answered and their answers, without asking the model again. It can be edited before it is used to write the spec. A question that was skipped is left out.
- R7 When the person goes back to the questions, a description they edited MUST stay as it is unless the idea or an answer changes. The app says so before it replaces their text.
- R8 The person MUST be able to go through a fixed list of questions without the model, also after the model failed or was stopped. An answer without questions counts as a failure.
- R9 The idea, the questions and the answers MUST survive leaving the page or closing the browser. Nothing is written to the project.

## Out of scope

- Questions that depend on the answer to the one before: that takes one request for each, which is slow with a small model.
- Reading the project's code to ask better questions.
- Guiding a change to a spec that exists.
- Translating the fixed list of questions.
