import { useEffect, useRef, type ReactNode } from "react";
import { describe, isAnswered, STANDARD_QUESTIONS, type GuideAnswer, type GuideQuestion } from "../shared/guide.ts";
import { ask } from "./api.ts";
import { Progress, TookOver, useAnswer, Writing, type Answer } from "./useAnswer.tsx";
import type { Guide, Work } from "./work.ts";

interface Props {
  work: Work;
  onChange(change: Partial<Work>): void;
  /** The spec being written. */
  answer: Answer | null;
  running: boolean;
  onStop(): void;
  onSend(): void;
}

/** A spec that has no text yet: the person describes the feature alone, or is guided (R1 of guide-description). */
export function NewSpec(p: Props) {
  const { work, onChange } = p;
  const way = work.way ?? (work.description.trim() ? "write" : undefined);
  const guide = work.guide ?? { idea: "", answers: [], at: -1 };
  // What was typed one way is the start of the other.
  const toGuide = () => onChange({ way: "guide", guide: { ...guide, idea: guide.idea.trim() ? guide.idea : work.description } });
  const toWrite = () => onChange({ way: "write", description: work.description.trim() ? work.description : guide.idea });
  const setGuide = (change: Partial<Guide>) => onChange({ guide: { ...guide, ...change } });

  if (!way) {
    return (
      <>
        <h1>New spec</h1>
        <p className="lead">It starts with a description of one feature. How do you want to write it?</p>
        <div className="ways">
          <button onClick={toWrite}>
            <strong>Write it myself</strong>
            <span>You know what you want. Describe it in your own words.</span>
          </button>
          <button onClick={toGuide}>
            <strong>Guide me</strong>
            <span>You have an idea. Answer a few questions about it, and they become the description.</span>
          </button>
        </div>
      </>
    );
  }
  const finished = guide.answers.length > 0 && guide.at >= guide.answers.length;
  if (way === "guide" && !finished) {
    return <Guided guide={guide} description={work.description} onGuide={setGuide} onDone={(g, description) => onChange({ guide: g, description })} onWrite={toWrite} />;
  }
  return (
    <>
      <h1>New spec</h1>
      <p className="lead">
        {way === "guide"
          ? "This is your feature, from your answers. Change anything you like. The model asks about what is still unclear."
          : "Describe one feature in your own words: who needs it, what they do, what they get. The model asks about what is unclear."}
      </p>
      <form className="card" onSubmit={(e) => { e.preventDefault(); p.onSend(); }}>
        <label>
          Your feature
          <textarea rows={way === "guide" ? 16 : 7} value={work.description} disabled={p.running} onChange={(e) => onChange({ description: e.target.value })} />
        </label>
        <p className="muted note">The model gets this text, your project's README and the titles of its other specs. Nothing is written to your project yet.</p>
        <div className="actions">
          {p.running ? <button key="stop" type="button" onClick={p.onStop}>Stop</button> : <button key="send" className="primary" disabled={!work.description.trim()}>Write the spec</button>}
          {p.running && p.answer && <Progress phase={p.answer.phase} />}
          {!p.running && (way === "guide"
            ? <button type="button" className="quiet" onClick={() => setGuide({ at: guide.answers.length - 1 })}>Back to the questions</button>
            : <button type="button" className="quiet" onClick={toGuide}>Guide me instead</button>)}
        </div>
      </form>
      {p.answer && <Writing answer={p.answer} running={p.running} open />}
    </>
  );
}

interface GuidedProps {
  guide: Guide;
  description: string;
  onGuide(change: Partial<Guide>): void;
  onDone(guide: Guide, description: string): void;
  onWrite(): void;
}

function Guided({ guide, description, onGuide, onDone, onWrite }: GuidedProps) {
  const { answer, running, start, stop } = useAnswer();
  const { idea, answers, at } = guide;
  const current = answers[at];
  const begin = (questions: GuideQuestion[]) => onGuide({ answers: questions.map((q) => ({ ...q, chosen: [], own: "" })), at: 0 });

  if (!current) {
    const asked = answers.length > 0;
    const go = () => {
      if (asked) onGuide({ at: 0 });
      else void start((signal, onEvent) => ask("/api/specs/questions", { idea }, signal, onEvent), { questions: begin });
    };
    return (
      <>
        <h1>New spec</h1>
        <p className="lead">Start with your idea, even if it is vague. The next questions make it precise.</p>
        <form className="card" onSubmit={(e) => { e.preventDefault(); go(); }}>
          <label>
            Your idea, in a sentence or two
            <textarea rows={3} value={idea} disabled={running} onChange={(e) => onGuide({ idea: e.target.value })} />
          </label>
          <p className="muted note">For example: members of the library can reserve a book that someone else has.</p>
          <p className="muted note">{asked ? "New questions remove the answers you gave." : "The model gets this text, your project's README and the titles of its other specs. The standard questions do not need the model."}</p>
          <div className="actions">
            {running ? <button key="stop" type="button" onClick={stop}>Stop</button> : <button key="send" className="primary" disabled={!idea.trim()}>{asked ? "Continue" : "Ask me questions"}</button>}
            {running && answer && <Progress phase={answer.phase} />}
            {!running && !asked && <button type="button" disabled={!idea.trim()} onClick={() => begin(STANDARD_QUESTIONS)}>Use the standard questions</button>}
            {!running && asked && <button type="button" onClick={() => onGuide({ answers: [] })}>Start with new questions</button>}
            {!running && <button type="button" className="quiet" onClick={onWrite}>Write it myself instead</button>}
          </div>
        </form>
        {answer && <Writing answer={answer} running={running} />}
      </>
    );
  }

  const last = at === answers.length - 1;
  const made = describe(idea, answers);
  // Text the person edited stays, unless the idea or an answer changed since (R7).
  const written = description.trim() !== "";
  const same = written && made === guide.made;
  const replaces = written && !same && description !== guide.made && description.trim() !== idea.trim();
  const change = (c: Partial<GuideAnswer>) => onGuide({ answers: answers.map((a, i) => (i === at ? { ...a, ...c } : a)) });
  const next = () => (last ? onDone({ ...guide, at: answers.length, made }, same ? description : made) : onGuide({ at: at + 1 }));

  return (
    <>
      <h1>New spec</h1>
      <p className="lead">{idea}</p>
      {answer && <TookOver answer={answer} />}
      <Question key={at} place={`Question ${at + 1} of ${answers.length}`} answer={current} onChange={change} onNext={next}>
        {last && replaces && <p className="notice older">Your answers will replace the description you wrote or edited.</p>}
        <div className="actions">
          <button className="primary">{last ? "See the description" : isAnswered(current) ? "Next" : "Skip"}</button>
          <button type="button" onClick={() => onGuide({ at: at - 1 })}>Back</button>
          <button type="button" className="quiet" onClick={onWrite}>Write it myself instead</button>
        </div>
      </Question>
    </>
  );
}

interface QuestionProps {
  place: string;
  answer: GuideAnswer;
  onChange(change: Partial<GuideAnswer>): void;
  onNext(): void;
  children: ReactNode;
}

function Question({ place, answer, onChange, onNext, children }: QuestionProps) {
  const { question, suggestions, chosen, own } = answer;
  const heading = useRef<HTMLHeadingElement>(null);
  useEffect(() => heading.current?.focus(), []); // each question is new to the keyboard and to a screen reader
  const toggle = (s: string) => onChange({ chosen: suggestions.filter((x) => chosen.includes(x) !== (x === s)) });
  return (
    <form className="card question" onSubmit={(e) => { e.preventDefault(); onNext(); }}>
      <p className="muted">{place}</p>
      <h2 ref={heading} tabIndex={-1} id="question">{question}</h2>
      {suggestions.length > 0 && (
        <fieldset aria-labelledby="question">
          <p className="muted">Choose all that fit.</p>
          {suggestions.map((s) => (
            <label key={s} className="suggestion">
              <input type="checkbox" checked={chosen.includes(s)} onChange={() => toggle(s)} />
              <span>{s}</span>
            </label>
          ))}
        </fieldset>
      )}
      <label>
        {suggestions.length > 0 ? "Or in your own words" : "Your answer"}
        <textarea rows={3} value={own} onChange={(e) => onChange({ own: e.target.value })} />
      </label>
      {children}
    </form>
  );
}
