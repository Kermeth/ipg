package agents

// GBNF grammars constraining structured agent output.
//
// Two hard-won constraints, measured against KoboldCpp 1.119:
//
//  1. An escaped backslash inside a character class — `[^"\\]` — makes the parser reject the
//     grammar, and KoboldCpp then generates COMPLETELY UNCONSTRAINED with no error at all.
//     Use `[^"]` or a positive class instead. Because that failure is silent, parsed output
//     must always be validated as if no grammar had been applied.
//
//  2. Every string here uses a tight positive class, so the grammar itself enforces
//     normalised slugs: the model cannot emit "Wounded" or "OFF BALANCE".
//
// Labels are deliberately absent. They come from the catalog in the campaign's language, so
// the model never picks display text — which shrinks the generation and stops an English
// label leaking into a Spanish campaign.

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
const SkillCheckGrammar = `root   ::= "{" ws "\"target\":" ws name "," ws "\"actor_tags\":" ws slugs "," ws "\"target_tags\":" ws slugs "," ws "\"on_miss\":" ws ops "," ws "\"on_partial\":" ws ops "," ws "\"on_full\":" ws ops ws "}"
slugs  ::= "[" ws (slug (ws "," ws slug)*)? ws "]"
ops    ::= "[" ws (op (ws "," ws op)*)? ws "]"
op     ::= "{" ws "\"owner\":" ws owner "," ws "\"slug\":" ws slug "," ws "\"polarity\":" ws pol "," ws "\"scope\":" ws scope ws "}"
owner  ::= "\"actor\"" | "\"target\""
pol    ::= "-1" | "1"
scope  ::= "\"exchange\"" | "\"scene\"" | "\"until-healed\"" | "\"campaign\""
slug   ::= "\"" [a-z0-9-]+ "\""
name   ::= "\"" [a-z0-9- ]* "\""
ws     ::= [ \t\n]*`
