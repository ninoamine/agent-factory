import assert from "node:assert/strict";
import { writeFile } from "node:fs/promises";
import { join } from "node:path";
import { test } from "node:test";
import { describe, readQuestions, STANDARD_QUESTIONS } from "../src/shared/guide.ts";
import { setup } from "./setup.ts";

const ANSWER = "Q: Who reserves a book?\n- Any member\n- Only adults\n\nQ: How long is it kept?\n- 3 days\n";
const WHO = { question: "Who reserves a book?", suggestions: ["Any member", "Only adults"] };
const LONG = { question: "How long is it kept?", suggestions: ["3 days"] };

test("R2 R3 R4 R9 an idea gets questions, the model gets nothing of the code, and nothing is written", async (t) => {
  const { project, model, call, events, put } = await setup(t, ANSWER);
  await writeFile(join(project, "README.md"), "The library app.");
  await writeFile(join(project, "secret.ts"), "const secret = 1");
  await put("other", "# Return a book\n\n## Requirements\n\n- R1 a\n");
  const got = await events("/api/specs/questions", { idea: "reserve a book" });
  assert.deepEqual(got.map((e) => e.type), ["text", "questions", "done"]);
  assert.deepEqual(got[1], { type: "questions", questions: [WHO, LONG] });
  const prompt = model.prompts[0]!;
  for (const part of ["reserve a book", "The library app.", "Return a book", "language of the idea"]) assert.ok(prompt.includes(part), part);
  assert.ok(!prompt.includes("secret"));
  assert.equal((await call("POST", "/api/specs/questions", { idea: " " })).status, 400);
  assert.equal((await call("GET", "/api/specs")).data.specs.length, 1);
});

test("R2 questions are read however the model decorates them, up to 7 with 4 suggestions", () => {
  assert.deepEqual(readQuestions("Here you go:\n- not one\n\n**Q1: Who reserves a book?**\n* Any member\n* **Only adults**\n* Any member\n\n2. How long is it kept?\n   a) 3 days\n"), [WHO, LONG]);
  assert.equal(readQuestions("### Question 1 : Qui réserve ?\n1. Un membre")[0]!.question, "Qui réserve ?");
  const many = readQuestions(Array.from({ length: 9 }, (_, i) => `Q: ${i}?\n- a\n- b\n- c\n- d\n- e`).join("\n"));
  assert.deepEqual([many.length, many[0]!.suggestions.length], [7, 4]);
});

test("R6 the description holds the idea and what was answered, and leaves out what was skipped", () => {
  const skipped = { question: "What can go wrong?", suggestions: ["Nothing"], chosen: [], own: " " };
  assert.equal(
    describe(" Reserve a book. ", [{ ...WHO, chosen: ["Any member"], own: "Not the staff" }, skipped, { ...LONG, chosen: [], own: "A week" }]),
    "Reserve a book.\n\nWho reserves a book?\n- Any member\n- Not the staff\n\nHow long is it kept?\n- A week",
  );
  assert.equal(describe("Reserve", [skipped]), "Reserve");
});

test("R8 an answer without questions is a failure, and the fixed list is there", async (t) => {
  const { events } = await setup(t, "What a nice idea.");
  const got = await events("/api/specs/questions", { idea: "x" });
  assert.deepEqual(got.map((e) => e.type), ["text", "error"]);
  assert.match((got[1] as { message: string }).message, /standard questions/);
  assert.equal(STANDARD_QUESTIONS.length, 6);
});
