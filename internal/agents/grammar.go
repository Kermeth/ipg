package agents

import (
	"strings"

	"ipg/internal/rules"
)

// GBNF grammars constraining structured agent output.
//
// Three hard-won constraints, all measured against KoboldCpp 1.119:
//
//  1. An escaped backslash inside a character class — `[^"\\]` — makes the parser reject the
//     grammar, and KoboldCpp then generates COMPLETELY UNCONSTRAINED with no error at all.
//     Use `[^"]` or a positive class instead. Because that failure is silent, parsed output
//     must always be validated as if no grammar had been applied.
//
//  2. Every string uses a tight positive class, so the grammar itself enforces normalised
//     slugs: the model cannot emit "Wounded" or "OFF BALANCE".
//
//  3. NO WHITESPACE RULE. A permissive `ws ::= [ \t\n]*` lets the model pretty-print, and on
//     a sequential local server every space and newline is a generated token. Removing it
//     cut a skill check from 208 completion tokens to 145, and 10.5s to 7.5s — a 29%
//     saving for output nothing reads by eye.
//
// Prose rules require a leading alphanumeric. A rule of the form `"\"" [chars]* "\""`
// accepts both "" and ",", and a real tick did once return an event of exactly ",". Making a
// degenerate sample structurally impossible beats validating for it afterwards.
//
// Labels and scopes are absent too. Both come from the catalog in the campaign's language, so
// the model never picks display text and never decides what being wounded means.

// RouterGrammar constrains the router to a single classification. Tiny by design: it runs on
// every turn, so it must cost almost nothing.
const RouterGrammar = `root ::= "{\"type\":\"" kind "\",\"target\":\"" name "\"}"
kind ::= "skill_check" | "npc_talk" | "narrate"
name ::= [a-zA-Z0-9- ]*`

// SkillCheckGrammar constrains the skill check to applicable tags plus pre-committed
// consequences for all three bands.
//
// Committing to consequences before the dice are rolled is the point: the model states the
// stakes without knowing the result, so it cannot quietly soften a failure.
//
// `name` is the target and is NOT a slug rule: it carries the short handle each present
// entity is offered under. The class was once `[a-z0-9- ]`, which excluded the underscore in
// a store id — so at the time the prompt showed ids, the grammar made it impossible to
// answer with one. It stays permissive because resolveTarget also accepts a character's name.
// SkillCheckGrammar is the shape when nobody is carrying anything a roll could ruin. The
// items case is built per call, because the handles differ every turn.
var SkillCheckGrammar = buildSkillCheckGrammar(nil, nil, false)

// buildSkillCheckGrammar enumerates the action kinds from rules, rather than repeating them.
//
// The vocabulary is the engine's — riders match against it — so a copy here would be a second
// list to keep in step, and the failure mode of them drifting is a rider that silently never
// fires. That is exactly the bug this field was added to fix.
//
// Kind comes FIRST in the object. A model that has already named the consequences is arguing
// for a classification that fits what it wrote; one that classifies first is answering the
// question that was asked.
//
// itemHandles are enumerated into the `owner` rule for that one call, which is the discipline
// AllowedMoves established: a handle nobody holds is UNEMITTABLE rather than merely discouraged,
// so the referee cannot break a sword that is not there. With nothing carried the rule is
// exactly what it has always been, and a turn where the player owns no items costs no tokens
// and no behaviour change at all.
// removable enumerates the slugs a `remove` may name, for the same reason and by the same rule.
//
// SPLITTING `op` INTO TWO ALTERNATIVES IS THE RISK, and it was measured rather than assumed.
// This file already records that a choice at an array boundary can bias a small model into
// answering nothing — straight after `[` the cheapest continuation is `]`, which is why the plot
// checker and the loremaster's RULES pass carry a whitespace rule. What was at risk here is
// therefore not removal but ADDITION: whether the referee still fills the bands at all.
// TestLiveRemovableArm runs the frozen single-alternative rule beside this one over the same
// attack, ten runs each, on a 26B Q4: **0 of 10 empty answers on both arms.** The bias does not
// appear here, and the difference between this shape and the ones that provoked it is that both
// alternatives begin with the same forced literal.
// A granted tag has no row to clear, so a removal aimed at one is a silent no-op — the grammar
// is where that is made impossible rather than merely unlikely. With nothing removable the arm
// is dropped and the referee can only add, which is what a turn with no written tags in play
// actually affords.
// pinned narrows the `actor` arm to the one handle Go has already decided on.
//
// The same discipline as AllowedMoves and the item handles: an actor the scene plan did not
// name is UNEMITTABLE rather than merely discouraged, so a referee asked to price a guard's
// attempt cannot quietly reassign it to the player. Unpinned, the arm is exactly the permissive
// `name` rule it has always been and the grammar is byte-for-byte unchanged.
func buildSkillCheckGrammar(itemHandles, removable []string, pinned bool) string {
	kinds := rules.ActionKinds()
	quoted := make([]string, 0, len(kinds))
	for _, k := range kinds {
		quoted = append(quoted, `"\"`+k+`\""`)
	}
	owners := []string{`"\"actor\""`, `"\"target\""`, `"\"scene\""`}
	for _, h := range itemHandles {
		owners = append(owners, `"\"`+h+`\""`)
	}
	// The op splits in two so the slug class can differ by op kind. An `add` may coin a slug
	// the campaign has never seen — that is how a referee names a new condition — while a
	// `remove` may only name something that has a row to clear.
	op := `op    ::= addop
addop ::= "{\"op\":\"add\",\"owner\":" owner ",\"slug\":" slug ",\"polarity\":" pol "}"`
	if len(removable) > 0 {
		quotedSlugs := make([]string, 0, len(removable))
		for _, sl := range removable {
			quotedSlugs = append(quotedSlugs, `"\"`+sl+`\""`)
		}
		op = `op    ::= addop | remop
addop ::= "{\"op\":\"add\",\"owner\":" owner ",\"slug\":" slug ",\"polarity\":" pol "}"
remop ::= "{\"op\":\"remove\",\"owner\":" owner ",\"slug\":" gone ",\"polarity\":" pol "}"
gone  ::= ` + strings.Join(quotedSlugs, " | ")
	}

	// PlayerHandle is the attempter's handle whoever they are, so pinning is one literal.
	actor := "name"
	actorRule := ""
	if pinned {
		actor = "who"
		actorRule = "\nwho   ::= " + `"\"` + PlayerHandle + `\""`
	}

	return `root  ::= "{\"kind\":" kind ",\"actor\":" ` + actor + ` ",\"target\":" name ",\"actor_tags\":" slugs ",\"target_tags\":" slugs ",\"on_miss\":" ops ",\"on_partial\":" ops ",\"on_full\":" ops "}"
kind  ::= ` + strings.Join(quoted, " | ") + `
slugs ::= "[" (slug ("," slug)*)? "]"
ops   ::= "[" (op ("," op)*)? "]"
` + op + `
owner ::= ` + strings.Join(owners, " | ") + `
pol   ::= "-1" | "1"
slug  ::= "\"" [a-z0-9-]+ "\""
name  ::= "\"" [a-zA-Z0-9_-]* "\""` + actorRule
}
