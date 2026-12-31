/** Questions that help to describe a feature. Used on both sides. */

export interface GuideQuestion {
  question: string;
  suggestions: string[];
}

export interface GuideAnswer extends GuideQuestion {
  /** The suggestions the person chose. */
  chosen: string[];
  /** What they typed. */
  own: string;
}

const MAX_QUESTIONS = 7;
const MAX_SUGGESTIONS = 4;

/** For when the model cannot help, or is too slow. */
export const STANDARD_QUESTIONS: GuideQuestion[] = [
  { question: "Who needs this, and what does it solve for them?", suggestions: [] },
  { question: "What do they do, step by step?", suggestions: [] },
  { question: "What do they see when it worked, while they wait, and when there is nothing to show yet?", suggestions: [] },
  { question: "Which rules and limits apply?", suggestions: ["Only signed-in people can use it", "People only see their own data", "Everyone can use it"] },
  { question: "What can go wrong, and what should happen then?", suggestions: ["Show what is wrong next to the field, and keep what was typed", "Ask for confirmation before something is deleted", "Show a message with a way to try again"] },
  { question: "What should this first version leave out?", suggestions: [] },
];

const plain = (text: string): string => text.replace(/\*\*/g, "").trim();

/** The questions in a model's answer, however it decorates them. Empty when there are none. */
export function readQuestions(answer: string): GuideQuestion[] {
  const found: GuideQuestion[] = [];
  for (const raw of answer.split(/\r?\n/)) {
    const line = plain(raw.replace(/^\s*#+\s*/, ""));
    const question = /^(?:[-*+]\s+)?Q(?:uestion)?\s*\d*\s*[:.)]\s*(.+)$/i.exec(line)?.[1] ?? /^\d+[.)]\s+(.+[?？])$/.exec(line)?.[1];
    if (question) {
      found.push({ question, suggestions: [] });
      continue;
    }
    const suggestion = /^(?:[-*+•]|\d+[.)]|[a-d][.)])\s+(.+)$/i.exec(line)?.[1];
    const last = found.at(-1);
    if (suggestion && last && last.suggestions.length < MAX_SUGGESTIONS && !last.suggestions.includes(suggestion)) last.suggestions.push(suggestion);
  }
  return found.slice(0, MAX_QUESTIONS);
}

export const isAnswered = (a: GuideAnswer): boolean => a.chosen.length > 0 || a.own.trim() !== "";

/** The description that the answers make, in the person's own words and choices only (R6). */
export function describe(idea: string, answers: GuideAnswer[]): string {
  const parts = answers.filter(isAnswered).map((a) => [a.question, ...[...a.chosen, a.own.trim()].filter(Boolean).map((t) => `- ${t}`)].join("\n"));
  return [idea.trim(), ...parts].join("\n\n");
}
