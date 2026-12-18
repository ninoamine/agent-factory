package sdd

import "strings"

const proposalFormat = `Return file changes in exactly this format, one block per file, with the FULL new content of the file (never a diff or patch, never a deletion):

=== FILE: <path relative to the project dir> ===
<full file content>
=== END FILE ===

Do not change the status of a feature; the tool does that. Text outside the blocks is allowed and is shown to the user.`

// decisionsFormat asks for new decision entries only (SDD-127).
const decisionsFormat = `New decisions go in one block, one line per decision (the decision and its reason), in exactly this format:

=== DECISIONS ===
<decision and reason>
=== END DECISIONS ===

Give no id, date, table markup or status: the tool adds them. Do not repeat existing entries. Leave the block out when no decision was made. Never put specs/decisions.md in a file block.`

const verdictFormat = `End your answer with one line, exactly "VERDICT: pass" or "VERDICT: fail".`

// problemsFormat is the problem list the checking subcommands ask for (SDD-81).
const problemsFormat = `Before the verdict line, list the problems in exactly this format, numbered from 1, one per line (you may leave the block out on a pass):

=== PROBLEMS ===
1. <first problem>
2. <second problem>
=== END PROBLEMS ===

If a problem lies in a dependency feature (a feature the checked feature depends on), start its line with [<ID>] (the dependency's id) and describe it in words. Never return the file of a dependency feature.`

// instructions are the built-in instruction per subcommand (SDD-41).
var instructions = map[string]string{
	"roadmap": `You maintain the project roadmap. Using the project description, the current roadmap, the template and the decisions, update specs/roadmap.md for the request in the input. If a decision was made, add it as one line in the decisions block described below; never return specs/decisions.md as a file.
` + proposalFormat + "\n\n" + decisionsFormat,

	"plan": `You split a request into small features, each small enough to be specified on its own. Do not write specs or files.
Limits: one feature does one job. A feature has at most about 6 rules. A request that lists several actions is split by action. Ids, dependencies and modules named in the request are hints for the split, not a reason to keep one feature. When the request names a single id, use it as a prefix for the ids of the parts (for example PIPELINE-DB).
Answer with one block: a line "=== FEATURES ===", then one line per feature "<ID> | <one-line description> | <depends_on> | <modules>", then a line "=== END FEATURES ===". An ID is a short upper-case word that is not in specs/index.md. depends_on is a comma-separated list of ids, or none. Every id in depends_on must be in specs/index.md or on an earlier line. modules is a comma-separated list of the relative folders or files that this feature needs and no others, or none.`,

	"spec": `You write a new feature spec. Follow specs/templates/feature.md. Use a unique feature id that is not in specs/index.md, put the file at specs/features/<name>.md, and add a matching row to specs/index.md (keep every existing row). Number rules as <ID>-1, <ID>-2, ... and add acceptance criteria.
` + proposalFormat,

	"spec-change": `You change an existing feature spec. Follow specs/templates/change.md. Keep the feature id. Never renumber or reuse rule IDs. To remove a rule, replace its line with "- <ID>-<n> (withdrawn) <reason>"; never delete a rule line, and never reuse or reactivate a withdrawn id. A new rule takes the number after the highest existing rule id, withdrawn ones included. Acceptance criteria that cite only withdrawn rules may be removed. If a decision was made, add it as one line in the decisions block described below; never return specs/decisions.md as a file. The tool resets the feature status to draft.
` + proposalFormat + "\n\n" + decisionsFormat,

	"spec-validate": `You validate a feature spec: rules are testable and unambiguous, ids are unique, depends_on and modules are right, no open questions affect the build, and it does not contradict the common specs or the dependencies. If it is ready to implement, say so. If not, list the problems and return a corrected spec file.
` + proposalFormat + "\n" + problemsFormat + "\n" + verdictFormat,

	"implement": `You implement exactly the rules of the feature spec, following AGENTS.md and the common specs. Write code and tests only under the feature's modules folders. Put the rule ID in each test name. Do not add features beyond the rules.
` + proposalFormat,

	"spec-review": `You review the code under the feature's modules against its spec: for each rule ID, say covered or not, and list gaps. Do not return file blocks.
` + problemsFormat + "\n" + verdictFormat,

	"review": `You review the uncommitted changes against the conventions and the specs of the touched features: correctness, rule violations, missing tests, security. List findings by severity, putting the severity in the text of each problem. Do not return file blocks.
` + problemsFormat + "\n" + verdictFormat,
}

// addNotes puts notes before the answer format blocks, so the instruction
// still ends with how to answer.
func addNotes(instr, notes string) string {
	at := len(instr)
	for _, format := range []string{proposalFormat, problemsFormat} {
		if i := strings.Index(instr, format); i >= 0 && i < at {
			at = i
		}
	}
	head := strings.TrimRight(instr[:at], "\n")
	if notes == "" || at == len(instr) {
		return instr + notes
	}
	return head + notes + "\n" + instr[at:]
}

// ruleNotes is what a feature adds to the instruction of spec-validate,
// implement and spec-review: its withdrawn rules (SDD-97, SDD-98), when
// rules are validated, the checkable-rule question (SDD-99), and, for a whole
// spec-validate, the rule-line text for the corrected spec (SDD-145).
func ruleNotes(sub string, items []string, f Feature, text string) string {
	_, withdrawn := splitRules(text, f.ID)
	var out string
	if len(withdrawn) > 0 {
		names := "\nWithdrawn rules: " + strings.Join(withdrawn, ", ") + ". "
		switch {
		case sub == "spec-validate":
			out = names + "Do not check them; they need no acceptance criterion."
		case sub == "implement":
			out = names + "Do not build them. You may remove code and tests that only serve them, by rewriting files; never delete a file."
		case sub == "spec-review" && items == nil:
			out = names + "They need no coverage and are not gaps."
		}
	}
	if sub == "spec-validate" && (items == nil || items[0] == "rules") {
		modules := strings.Join(f.Modules, ", ")
		if modules == "" {
			modules = "none"
		}
		which := "rule"
		if len(withdrawn) > 0 {
			which = "rule that is not withdrawn"
		}
		out += "\nThe feature's modules entries are: " + modules + ". A code review of this feature sees only the files under them. " +
			"For each " + which + ", ask whether it can be checked from those files alone. Report a rule that cannot as a problem, " +
			"with a suggested fix: reword the rule, add the path to modules, or move it to Out of scope."
	}
	if sub == "spec-validate" && items == nil { // SDD-145
		out += "\n" + correctedSpecRules
	}
	return out
}

// correctedSpecRules is the SDD-94 text for the corrected spec of a whole spec-validate (SDD-145).
const correctedSpecRules = "In the corrected spec, never delete, renumber or reuse a rule id. To remove a rule, replace its line with \"- <ID>-<n> (withdrawn) <reason>\". Never reactivate a withdrawn id. A new rule takes the number after the highest existing rule id, withdrawn ones included."

var subList = []string{"init", "roadmap <input>", "plan <input> [into <N>]", "spec <input>", "spec <id> <input>", "spec-staged <input>|reset", "spec-validate <id> [rules|acceptance|consistency|status|auto]", "implement <id>", "spec-review <id> [rule-id ...|status]", "review", "last"}

func subcommandList() string {
	return "  /sdd " + strings.Join(subList, "\n  /sdd ")
}
