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
