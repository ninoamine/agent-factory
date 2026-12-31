/** What the model is asked. One message each, so that every model and server can take it. */

const FORMAT = `# <a short title>

## Goal

<one to three sentences: who needs this, what they can do once it exists>

## Requirements

- R1 <one thing the product must do>
- R2 <the next one>

## Out of scope

- <something a reader could expect, that this feature leaves out>

## Open questions

- <a decision only the person can make>`;

const RULES = `Rules:
- Cover everything the description asks for, and nothing it does not.
- Each requirement is one behavior that a person or a test can check from the outside, with the exact limits, messages or states that matter. No vague words such as "fast", "easy" or "properly".
- Say what happens when things go wrong: missing or invalid input, something not found, no permission.
- Say what the product does, not how the code does it, unless the person asked for a technology.
- Use as few requirements as cover the feature: usually 4 to 12.
- Never invent a fact about the person's business. When something important is not said, write it under Open questions. At most 5 questions, the most important first. Leave that section out when nothing important is missing.
- Write in the language the person used. Keep the four section titles in English, and the R numbers, exactly as shown.
- Answer with the spec only, in Markdown. No introduction, no comment, no code fence.`;

const block = (name: string, text: string): string => `<${name}>\n${text.trim()}\n</${name}>`;

const project = (files: { path: string; text: string }[]): string =>
  `<files_of_the_project>\n${files.map((f) => `<file path="${f.path}">\n${f.text.replace(/\n?$/, "\n")}</file>`).join("\n")}\n</files_of_the_project>`;

export interface Context {
  readme: string;
  /** Titles of the project's other specs. */
  specs: string[];
}

function about(c: Context): string[] {
  return [
    ...(c.readme.trim() ? [block("project_readme", c.readme)] : []),
    ...(c.specs.length > 0 ? [block("other_specs_of_this_project", c.specs.map((s) => `- ${s}`).join("\n"))] : []),
  ];
}

export function draftPrompt(description: string, context: Context): string {
  return [
    "Write the spec of one feature of a software project, from the description a person gives.",
    ...about(context),
    block("description", description),
    `Use this format:\n\n${FORMAT}`,
    RULES,
  ].join("\n\n");
}

/** Asks for the questions that help a person to describe a feature (R2 of guide-description). */
export function questionsPrompt(idea: string, context: Context): string {
  return [
    "A person has an idea for one feature of a software project, and finds it hard to describe. Write the questions that help them. Their answers become the description that a spec is written from.",
    ...about(context),
    block("idea", idea),
    `Ask one question about each of these, in this order:
1. who needs it, and what it solves for them
2. what they do, step by step
3. what they see: the result, while they wait, and when there is nothing to show yet
4. the rules and limits that apply
5. what can go wrong, and what happens then
6. what this first version leaves out`,
    `Use this format:

Q: <a question>
- <a possible answer>
- <another one>

Q: <the next question>
- <...>`,
    `Rules:
- Make each question about this idea, with its own words, not a general one. Leave out a question that the idea already answers.
- A question is one short sentence that someone who is not a developer understands. No technical terms, unless the idea uses them.
- Under each question, give 2 to 4 possible answers that differ from each other. Each is one short, concrete sentence that makes sense on its own, with real limits or messages where they matter. The person can choose several, or write their own.
- Do not suggest "other", "none" or "I do not know".
- Write in the language of the idea. Keep "Q:" exactly as shown.
- Answer with the questions only. No introduction, no comment.`,
  ].join("\n\n");
}

export interface Revision {
  body: string;
  answers: { question: string; answer: string }[];
  change: string;
}

export function revisePrompt(r: Revision, context: Context): string {
  return [
    "Update the spec of one feature of a software project, as the person asks.",
    ...about(context),
    block("current_spec", r.body),
    ...(r.answers.length > 0 ? [block("answers_to_open_questions", r.answers.map((a) => `Question: ${a.question}\nAnswer: ${a.answer}`).join("\n\n"))] : []),
    ...(r.change ? [block("change_asked_for", r.change)] : []),
    `Work the answers and the change into the goal, the requirements and what is out of scope. Then:
- Remove each question that is answered. Keep the ones that are not. Add a question only if an answer raises a new important one.
- Keep the title, unless the person asks for another.
- Keep every requirement that is not affected word for word, with its number.
- A new requirement takes the next number after the highest one. Never give the number of a removed requirement to another.
- Return the whole spec, not only what changed.`,
    `The format is:\n\n${FORMAT}`,
    RULES,
  ].join("\n\n");
}

const TASKS_FORMAT = `# Tasks: <title of the spec>

## T1 <short title, starting with a verb>

- Covers: R1, R2

<what to build, in one to five sentences: the behavior, and the tests that check it>

## T2 <the next one>

- Covers: R3

<...>`;

const TASKS_RULES = `Rules:
- Each task is one small step that a developer could review in a few minutes: about one to five files.
- Order them so that each builds only on the ones before it, and the project works after every one.
- When the project has no code yet, the first task sets it up so that its tests can run: the files that declare dependencies, the .gitignore, the test setup with one first test that passes, and an example of every setting the person has to provide. It leaves the behavior the spec describes to the next tasks, so it may cover no requirement: "- Covers: none".
- When tests need a service, such as a database, the task that sets it up, for the tests too, comes no later than the first task that uses it. Never leave it to the end.
- The person runs the project's tests after every task, so they must be able to pass then.
- Tests belong to the task whose behavior they check, not to a task of their own at the end.
- Every requirement is covered by at least one task, and apart from the setup nothing is built that no requirement asks for. Do not put all the behavior in one task.
- Use as few tasks as that allows: usually 3 to 10.
- Name files, technologies and libraries only when the spec or the project already does.
- Write in the language of the spec. Keep "T1", "Covers" and the R numbers exactly as shown.
- Answer with the list only, in Markdown. No introduction, no comment, no code fence.`;

export function tasksPrompt(spec: string, names: string[], current?: { body: string; change: string }): string {
  return [
    "Split the spec of a feature into the tasks a developer will build one after the other.",
    ...(names.length > 0 ? [block("files_of_the_project", names.join("\n"))] : ["The project has no code yet."]),
    block("spec", spec),
    ...(current
      ? [
          block("current_tasks", current.body),
          ...(current.change ? [block("change_asked_for", current.change)] : []),
          `Update the current tasks so that they fit the spec${current.change ? " and the change asked for" : ""}. Leave each task whose state is "done" exactly as it is, with its number: it is already built. Give new tasks the next free numbers. Return the whole list.`,
        ]
      : []),
    `Use this format:\n\n${TASKS_FORMAT}`,
    TASKS_RULES,
  ].join("\n\n");
}

export interface BuildContext {
  spec: string;
  tasks: string;
  /** "T3 Delete a book" */
  task: string;
  done: boolean;
  /** What the person adds, or says is wrong. */
  note: string;
  /** The checks that failed after this task, with their output. */
  failure: string;
  /** The commands the person checks the project with, one per line. */
  checks: string;
  /** Whether the files already hold a proposal for this task. */
  started: boolean;
  files: { path: string; text: string }[];
  /** Files that exist and are not shown. */
  names: string[];
  /** Why the last answer could not be used. */
  problem?: string;
}

const ANSWER = `Answer with the files to change, each in one of these blocks. The tags stand alone on their line, and the text between them is taken exactly as it is, so do not add a code fence.

A new file, or a small file to rewrite, with its whole text:

<file path="folder/name.ext">
the whole text of the file
</file>

A change in a larger file that exists. The lines under SEARCH are copied exactly from the file, with their indentation, and are found there only once:

<edit path="folder/name.ext">
<<<<<<< SEARCH
the lines to replace
=======
the new lines
>>>>>>> REPLACE
</edit>

A file to remove:

<delete path="folder/name.ext"/>`;

const FIX_RULES = `
- Correct the cause, not the symptom, and change nothing the failure does not need.
- Never delete, skip or weaken a test to make it pass. Change a test only when it contradicts the spec or cannot run as it is written.
- When a version does not exist, take one that the output lists, or a lower limit.`;

const FOR_PERSON = `When no change of the files can fix the failure, because something is missing on the person's computer, such as an .env file, a program or a service that is not running, answer with no file block and only this:

<for_the_person>
what is missing, and the exact steps to put it right
</for_the_person>`;

export function buildPrompt(c: BuildContext): string {
  const work = c.started
    ? `The files below already hold your proposal for ${c.task}, which is not accepted yet. Improve it as the person says.`
    : c.done
      ? `${c.task} is already built. ${c.failure ? "The project's checks fail now. Find the cause in their output and correct it." : "Correct it as the person says."}`
      : `Build ${c.task}, and only that task. The tasks before it that are done are already in the files. Later tasks come later.`;
  return [
    "You are a careful developer working on a software project, one small task at a time.",
    block("spec", c.spec),
    block("tasks", c.tasks),
    ...(c.files.length > 0 ? [project(c.files)] : ["The project has no files yet."]),
    ...(c.names.length > 0 ? [block("other_files_not_shown", c.names.slice(0, 2_000).join("\n"))] : []),
    work,
    ...(c.failure ? [block("failed_checks", c.failure)] : []),
    ...(c.note ? [block("what_the_person_says", c.note)] : []),
    ...(c.checks ? [block("commands_the_person_checks_the_project_with", c.checks)] : []),
    `Rules:
- Meet the requirements the task covers, to the letter: exact limits, messages and states.
- Write the tests the task asks for, in the way the project already tests.
- Follow the style, structure and libraries of the project. Change nothing the task does not need.
- Write complete, working code. No placeholder, no "rest of the file here".
- Declare every new dependency where the project declares them. Your knowledge of versions may be out of date, so give a lower limit you are sure of rather than one exact version.
- Add all that the new files need to run: settings with an example, ignore rules, and any database or service the tests use, created before they use it.
- Never write a real password or key. Read it from the environment.${c.failure ? FIX_RULES : ""}`,
    ANSWER,
    ...(c.failure ? [FOR_PERSON] : []),
    "Start with one or two sentences on what you did and how to check it. Then the blocks.",
    ...(c.problem ? [`Your last answer could not be used: ${c.problem} Answer again, with all the blocks.`] : []),
  ].join("\n\n");
}

/** Asks which files to show, when they do not all fit (R6 of build-tasks). */
export function pickPrompt(c: Omit<BuildContext, "files" | "names" | "problem">, names: string[], budget: number): string {
  return [
    `You will soon do this task on a software project: ${c.task}. First choose the files you need to read.`,
    block("spec", c.spec),
    block("tasks", c.tasks),
    ...(c.failure ? [block("failed_checks", c.failure)] : []),
    ...(c.note ? [block("what_the_person_says", c.note)] : []),
    block("files_of_the_project", names.join("\n")),
    `Choose the files you will change, the ones they use, their tests, and the files that declare dependencies. Together they may have at most ${budget} characters. Answer with one path on each line, the most important first, and nothing else.`,
  ].join("\n\n");
}

/** Asks for a verdict on one requirement. What differs between two requirements comes last, so that servers can reuse the rest. */
export function verifyPrompt(spec: string, requirement: string, files: { path: string; text: string }[], names: string[]): string {
  return [
    "You are a strict reviewer. You check whether the code of a software project does what one requirement of its spec says. You read the code, you do not run it.",
    block("spec", spec),
    ...(files.length > 0 ? [project(files)] : ["The project has no files yet."]),
    ...(names.length > 0 ? [block("other_files_not_shown", names.slice(0, 2_000).join("\n"))] : []),
    `Work like this:
1. Split the requirement into each separate thing it asks for: every condition, limit, message and state.
2. For each one, find the code that does it, and follow what it really does. A comment, a name or a test alone does not prove that the code does it.
3. Then give the verdict.

Answer in this format and add nothing else:

- yes: <one thing the requirement asks for, that the code does>
- no: <one thing it asks for that the code does not do, or does differently, and how>

Verdict: <met, not met or cannot tell>
Why: <one or two sentences for the person>
Quotes:
- folder/name.ext: \`one line copied exactly from that file, that proves it\`
- tests/name.ext: \`one line of a test that checks it, if there is one\`

Rules:
- "met" only when everything the requirement asks for is there. One "no" makes it "not met".
- "cannot tell" only when reading the code cannot show it, such as what people think of it, how it looks or how fast it is, or when the file that would show it is not among the files above.
- Judge this requirement only, by its words. Do not ask for more than it says. When it leaves open how something is done, any way counts: an error that is raised, for example, does refuse.
- Quote one to five lines, each exactly as it is in the file, after the real path of that file.
- Decide before you write. Give one verdict and stop after the quotes.
- Write in the language of the spec. Keep "yes", "no", "Verdict", "Why", "Quotes" and the three verdicts in English.`,
    block("requirement_to_check", requirement),
  ].join("\n\n");
}

export function pickForRequirement(spec: string, requirement: string, names: string[], budget: number): string {
  return [
    "You will soon check whether the code of a software project does what one requirement of its spec says. First choose the files you need to read.",
    block("spec", spec),
    block("files_of_the_project", names.join("\n")),
    block("requirement_to_check", requirement),
    `Choose the files that would hold this behavior, the ones they use, and their tests. Together they may have at most ${budget} characters. Answer with one path on each line, the most important first, and nothing else.`,
  ].join("\n\n");
}
