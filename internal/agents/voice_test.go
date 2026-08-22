package agents

import (
	"strings"
	"testing"
)

// The complaint that produced the split, in one assertion: an ordinary turn came back as a
// single Narrator-attributed block containing the room, three people's actions and two
// people's dialogue.
//
// It is not a presentation bug. The "who is told what" table denies the Narrator every NPC's
// card, secrets, voice and memory ON PURPOSE, so each line it wrote for a character came from
// the one agent in the app that cannot know what that character knows. The prompt now says so
// twice — once about words, once about deeds.
func TestTheNarratorMayNotPlayTheCast(t *testing.T) {
	sys := (&Narrator{}).systemPrompt(sampleInput())

	if !strings.Contains(sys, castRule()) {
		t.Fatalf("the Narrator was not told to leave the cast alone:\n%s", sys)
	}
	// The old wording. Its removal is the whole change, so it is worth failing a build over:
	// left in place beside castRule it is a direct contradiction, and a small model handed two
	// opposed instructions follows the more permissive one.
	if strings.Contains(sys, "Other people may speak, and should") {
		t.Errorf("the licence to speak for everyone survived:\n%s", sys)
	}
	// The player's own rule is untouched. Widening it to the cast must not have quietly
	// dissolved the narrower one it grew out of.
	if !strings.Contains(sys, silenceRule("Aria")) {
		t.Errorf("the player's silence rule was displaced:\n%s", sys)
	}
}

// State is not action, and a scene where nobody may even be mentioned is a scene with nobody
// in it. The line is drawn at choice: where somebody is standing is the room's business, what
// they decide to do about it is theirs.
func TestTheCastRuleAllowsDescribingPeople(t *testing.T) {
	rule := castRule()
	for _, want := range []string{"where someone is", "may not move them"} {
		if !strings.Contains(rule, want) {
			t.Errorf("the allowance is missing %q:\n%s", want, rule)
		}
	}
}

// The opening keeps what the Narrator lost, and the reason is that it has no responder behind
// it: one establishing beat over an empty transcript, raised before any turn loop exists to
// hand a character their own line.
func TestTheOpeningMayStillLetPeopleSpeak(t *testing.T) {
	sys := (&Narrator{}).openingPrompt(OpeningInput{
		CharacterName: "Aria",
		Present:       []Presence{{Name: "Torvin"}},
	})

	if !strings.Contains(sys, othersMaySpeak) {
		t.Errorf("the opening lost its allowance:\n%s", sys)
	}
	if strings.Contains(sys, castRule()) {
		t.Errorf("the per-turn rule leaked into the opening:\n%s", sys)
	}
	if !strings.Contains(sys, silenceRule("Aria")) {
		t.Errorf("the opening lost the player's silence rule:\n%s", sys)
	}
}

// A fight is the one place the Narrator must describe what other people did, because Go
// already decided it — every enemy action came out of rules.Resolve and is on the board the
// player is looking at. Without an explicit exemption the rule above and the round block are
// in flat contradiction, and the model resolves that by describing neither properly.
func TestTheFightRoundIsExemptFromTheCastRule(t *testing.T) {
	block := RoundBlock([]string{"the bandit swings at Aria and misses"})

	if !strings.Contains(block, "exception") {
		t.Errorf("the round block does not claim its exemption:\n%s", block)
	}
	// The exemption is for deeds only. An enemy who starts talking is back to being a
	// character the Narrator has never been shown.
	if !strings.Contains(block, "may still not speak") {
		t.Errorf("the exemption does not stop at dialogue:\n%s", block)
	}
	if !strings.Contains(block, "do not soften or worsen any of it") {
		t.Errorf("the re-adjudication guard was lost:\n%s", block)
	}
}

// What a character sees as they open their mouth. It reaches them through the system prompt
// rather than as another message, because the transcript is a strict alternation ending in the
// player's line and the narration belongs after it — appended as a second assistant message it
// would leave the request ending on an assistant turn.
func TestTheAnsweringCharacterIsToldWhatJustHappened(t *testing.T) {
	sys := (&NPC{}).systemPrompt(NPCInput{
		PlayerName: "Aria",
		Digest:     "You are Torvin, a smith.",
		Happening:  "The lantern gutters and the door bangs shut in the wind.",
	})

	if !strings.Contains(sys, "The lantern gutters") {
		t.Fatalf("the beat did not reach them:\n%s", sys)
	}
	// Handed a paragraph with no stated purpose a small model summarises it back, which is the
	// pressure block's finding in a different agent. The instruction is what turns it into a
	// reaction.
	if !strings.Contains(sys, "Answer into it") {
		t.Errorf("the beat was handed over with nothing to do with it:\n%s", sys)
	}
	if !strings.Contains(sys, "does not need describing again") {
		t.Errorf("nothing stops them continuing the narration:\n%s", sys)
	}
}

// Most turns have no beat and no narration behind them — an npc_talk is the player speaking
// directly to somebody — and an empty section is an invitation to invent content to fill it.
func TestNoBeatMeansNoSections(t *testing.T) {
	sys := (&NPC{}).systemPrompt(NPCInput{PlayerName: "Aria", Digest: "You are Torvin."})

	for _, unwanted := range []string{"What just happened", "What you do this beat"} {
		if strings.Contains(sys, unwanted) {
			t.Errorf("empty section %q rendered:\n%s", unwanted, sys)
		}
	}
}

// A voiced move is handed to the mouth that can make it, in the same shape the Narrator gets
// its own: the gloss, never the slug, and never named aloud.
func TestAVoicedMoveReachesTheCharacterAsAnInstruction(t *testing.T) {
	gloss := MoveGloss("offer-a-deal-with-a-price", "en")
	sys := (&NPC{}).systemPrompt(NPCInput{PlayerName: "Aria", Digest: "You are Torvin.", Beat: gloss})

	if !strings.Contains(sys, gloss) {
		t.Fatalf("the move did not reach them:\n%s", sys)
	}
	if strings.Contains(sys, "offer-a-deal-with-a-price") {
		t.Errorf("the character was handed a slug rather than a gloss:\n%s", sys)
	}
	if !strings.Contains(sys, "without naming it") {
		t.Errorf("nothing stops them announcing the move:\n%s", sys)
	}
}

// The defect this exists for, stated as a test. A player asked why they were carrying a wound;
// the answer was an ambush three turns back that missed by one, and the beat describing it has
// a blade glancing off a gambeson and a guard stumbling clear — accurate about the miss, silent
// about the price. The Narrator receives rules.Readout, which is arithmetic. It was never told
// a wound had landed, so it could not have written one.
func TestTheNarratorIsToldWhatTheDiceChanged(t *testing.T) {
	in := sampleInput()
	in.Outcome = "2d6=6  -exposed  +suspicious-of-you  = 6 -> MISS"
	in.Aftermath = AftermathBlock([]Consequence{
		{Who: "Aria", Label: "wounded"},
		{Who: "the Guard", Label: "armed", Good: true},
	})
	sys := (&Narrator{}).systemPrompt(in)

	if !strings.Contains(sys, "## What the dice changed") {
		t.Fatalf("no aftermath section:\n%s", sys)
	}
	if !strings.Contains(sys, "Aria is now wounded.") {
		t.Errorf("the consequence did not reach the prompt:\n%s", sys)
	}
	// Beside the readout, not instead of it. The two answer different questions and neither is
	// recoverable from the other: one is what the dice were, the other is what they cost.
	if !strings.Contains(sys, in.Outcome) {
		t.Errorf("the readout was displaced by the aftermath:\n%s", sys)
	}
	if strings.Index(sys, in.Outcome) > strings.Index(sys, "## What the dice changed") {
		t.Error("the cost is stated before the roll that caused it")
	}
}

// A turn with no dice in it is most turns, and an empty section is an invitation to invent
// content to fill it — which here means inventing an injury nobody rolled for.
func TestNoDiceMeansNoAftermathSection(t *testing.T) {
	if sys := (&Narrator{}).systemPrompt(sampleInput()); strings.Contains(sys, "What the dice changed") {
		t.Errorf("an empty aftermath section rendered:\n%s", sys)
	}
	if block := AftermathBlock(nil); block != "" {
		t.Errorf("an empty consequence list rendered a block:\n%s", block)
	}
	// A consequence nobody can be named for is dropped rather than rendered anonymously: a
	// beat told to describe a change to somebody unnamed will name somebody.
	if block := AftermathBlock([]Consequence{{Label: "wounded"}, {Who: "Aria"}}); block != "" {
		t.Errorf("a nameless or labelless consequence survived:\n%s", block)
	}
}

// The framing is the whole of it. RoundBlock learned this first: handed a mechanical result
// with no instruction, a model re-adjudicates it — there, a hit softened into a near miss;
// here, a wound written as a scare. Either way the prose disagrees with state the engine has
// already committed to the database.
func TestTheAftermathIsStatedAsAlreadyTrue(t *testing.T) {
	block := AftermathBlock([]Consequence{{Who: "Aria", Label: "wounded"}})

	for _, want := range []string{
		"already been written down", // it happened; it is not a proposal
		"without softening it",      // the re-adjudication guard
		"without naming",            // the scene opening's rule: no game terms in the prose
		"true by the end of it",     // the constraint, not the advice
	} {
		if !strings.Contains(block, want) {
			t.Errorf("the block is missing %q:\n%s", want, block)
		}
	}
}

// Which way a consequence cuts changes the sentence. A model reading only "armed" cannot tell
// whether that is good news, and a lifted condition is a different beat from a gained one.
func TestAConsequenceReadsTheWayItLands(t *testing.T) {
	cases := []struct {
		c    Consequence
		want string
	}{
		{Consequence{Who: "Aria", Label: "wounded"}, "Aria is now wounded."},
		{Consequence{Who: "Aria", Label: "braced", Good: true}, "Aria is now braced."},
		{Consequence{Who: "Aria", Label: "wounded", Gone: true}, "Aria is no longer wounded."},
		{Consequence{Who: "Aria", Label: "the high ground", Gone: true, Good: true}, "Aria has lost the high ground."},
	}
	for _, c := range cases {
		if block := AftermathBlock([]Consequence{c.c}); !strings.Contains(block, c.want) {
			t.Errorf("wanted %q:\n%s", c.want, block)
		}
	}
}
