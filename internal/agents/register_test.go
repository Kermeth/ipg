package agents

import (
	"slices"
	"strings"
	"testing"

	"ipg/internal/rules"
)

// The directive renders to NOTHING at the default register, and that is what makes every
// measurement in this package's CLAUDE.md still stand.
//
// openingPaceRule is the precedent: it renders to "" at `even` so the ordinary opening prompt
// is byte-for-byte the one every figure was taken against. A negative assertion, in the shape
// used to keep Canon from creeping back into the referee.
func TestTheRegisterDirectiveIsAbsentAtStandard(t *testing.T) {
	for _, register := range []string{"", rules.RegisterStandard, "nonsense"} {
		if got := registerDirective(register); got != "" {
			t.Errorf("registerDirective(%q) rendered %q, want nothing", register, got)
		}
	}
	if registerDirective(rules.RegisterIntimate) == "" {
		t.Fatal("the directive renders nothing at the register that asked for it")
	}
}

// It reaches the three prose agents and no others, and it sits at the end.
//
// The end of the SYSTEM prompt is languageDirective's slot, where a small model weights
// hardest for a STANDING instruction — unlike beatTrailer and personReminder, which have to
// ride on the user message because they compete with the transcript.
func TestTheRegisterDirectiveReachesTheProseAgents(t *testing.T) {
	marker := "Do not skip ahead"

	narrator := (&Narrator{}).systemPrompt(NarratorInput{CharacterName: "Kess"})
	if strings.Contains(narrator, marker) {
		t.Error("the Narrator carries the directive in a standard campaign")
	}
	narrator = (&Narrator{}).systemPrompt(NarratorInput{
		CharacterName: "Kess", Register: rules.RegisterIntimate,
	})
	if !strings.Contains(narrator, marker) {
		t.Error("the Narrator does not carry the directive in an intimate campaign")
	}

	npc := (&NPC{}).systemPrompt(NPCInput{Name: "Sera", Register: rules.RegisterIntimate})
	if !strings.Contains(npc, marker) {
		t.Error("the answering character does not carry the directive")
	}

	opening := (&Narrator{}).openingPrompt(OpeningInput{CharacterName: "Kess", Register: rules.RegisterIntimate})
	if !strings.Contains(opening, marker) {
		t.Error("the scene opening does not carry the directive")
	}
}

// The intimate moves are UNEMITTABLE in a standard campaign rather than merely unlikely.
//
// The discipline AllowedMoves, StayHandle and premise.go all arrived at: remove the cheap
// alternative rather than argue with it in words. A move absent from the allowed set is absent
// from the grammar built out of it.
func TestTheIntimateMovesAreHeldBackAtStandard(t *testing.T) {
	var intimate []string
	for slug, m := range moveCatalog {
		if m.Intimate {
			intimate = append(intimate, slug)
		}
	}
	if len(intimate) == 0 {
		t.Fatal("no move is marked intimate, so the flag is not being parsed at all")
	}

	for _, band := range []string{bandNone, bandMiss, bandPartial, bandFull} {
		standard := AllowedMoves(band, nil, PaceEven)
		for _, slug := range intimate {
			if slices.Contains(standard, slug) {
				t.Errorf("band %q offers %q to a standard campaign", band, slug)
			}
		}
	}

	// And they are reachable in the register that asked for them, on the band a quiet scene
	// actually runs on. A flag that only ever removes things would be indistinguishable from
	// a parse failure.
	got := AllowedMovesFor(bandNone, nil, PaceEven, rules.RegisterIntimate)
	var reached int
	for _, slug := range intimate {
		if slices.Contains(got, slug) {
			reached++
		}
	}
	if reached == 0 {
		t.Errorf("an intimate campaign reaches none of %v on a dice-less beat", intimate)
	}
}

// One intimate move must survive WorldMoves, and this is not a nicety.
//
// WorldMoves strips every voiced move whenever nobody is going to answer, and falls back to the
// UNNARROWED set when narrowing empties it. So a register whose additions were voiced end to
// end would hand the Narrator the eleven adversarial moves again on exactly the beats where it
// is carrying the scene alone — which is the defect this register exists to fix.
func TestAnIntimateMoveSurvivesWithNobodyToSpeak(t *testing.T) {
	allowed := WorldMoves(AllowedMovesFor(bandNone, nil, PaceEven, rules.RegisterIntimate))
	for _, slug := range allowed {
		if moveCatalog[slug].Intimate {
			return
		}
	}
	t.Errorf("no intimate move survives a beat with nobody to answer: %v", allowed)
}
