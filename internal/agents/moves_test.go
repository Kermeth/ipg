package agents

import (
	"slices"
	"strings"
	"testing"

	"ipg/internal/rules"
)

// A miss is the one moment the fiction has already justified a cost. Everything the world may
// do there should press; nothing soft belongs in the list.
func TestAMissAllowsOnlyHardMoves(t *testing.T) {
	allowed := AllowedMoves(bandMiss, nil, PaceEven)
	if len(allowed) == 0 {
		t.Fatal("a miss allows nothing at all")
	}
	for _, slug := range allowed {
		if !moveCatalog[slug].Hard {
			t.Errorf("%q is soft and was offered on a miss", slug)
		}
	}
}

// The reverse: a clean success must not be answered by taking something away. That is the
// move a player reads as the game cheating.
func TestAFullSuccessNeverCosts(t *testing.T) {
	for _, slug := range AllowedMoves(bandFull, nil, PaceEven) {
		if moveCatalog[slug].Hard {
			t.Errorf("%q is hard and was offered after a full success", slug)
		}
	}
}

// Two hard beats in a row is as monotonous as none, and the fix for "nothing ever happens"
// must not become "everything always happens".
func TestTwoHardBeatsBuyRelief(t *testing.T) {
	recent := []string{"inflict-a-cost", "separate-them"}
	for _, slug := range AllowedMoves(bandPartial, recent, PaceEven) {
		if moveCatalog[slug].Hard {
			t.Errorf("%q offered after two hard beats in a row", slug)
		}
	}
}

// Except on a miss. The dice have already said this costs something, and a run of bad luck
// answered with three gentle beats is the engine promising a consequence and then withholding
// it — which is the failure the whole band system exists to prevent.
func TestAMissStillCostsAfterTwoHardBeats(t *testing.T) {
	recent := []string{"inflict-a-cost", "separate-them"}
	allowed := AllowedMoves(bandMiss, recent, PaceEven)
	if len(allowed) == 0 {
		t.Fatal("a miss allows nothing")
	}
	for _, slug := range allowed {
		if !moveCatalog[slug].Hard {
			t.Errorf("%q is soft and was offered on a miss", slug)
		}
	}
}

// And the pressure valve cannot be held open. Three quiet beats is the scene going to sleep,
// which is the complaint this milestone answers.
func TestQuietCannotRunThreeDeep(t *testing.T) {
	recent := []string{QuietMove, QuietMove}
	if slices.Contains(AllowedMoves(bandNone, recent, PaceEven), QuietMove) {
		t.Error("a third quiet beat in a row was allowed")
	}
}

// The fuse. Without it, the world can only cost the player something when they roll and miss,
// so a scene where nobody rolls is a scene where nothing can go wrong.
func TestPatienceUnlocksAHardMoveWithNoDice(t *testing.T) {
	soft := []string{"reveal-an-unwelcome-truth", "show-a-sign-of-an-approaching-threat", "offer-a-deal-with-a-price"}
	if len(soft) != PatienceLimit {
		t.Fatalf("the test's run is %d beats, PatienceLimit is %d", len(soft), PatienceLimit)
	}

	patient := AllowedMoves(bandNone, soft, PaceEven)
	hard := 0
	for _, slug := range patient {
		if moveCatalog[slug].Hard {
			hard++
		}
	}
	if hard == 0 {
		t.Errorf("three soft beats bought no pressure at all: %v", patient)
	}

	// One beat short of the limit, the world is still being patient.
	if got := AllowedMoves(bandNone, soft[:PatienceLimit-1], PaceEven); len(got) >= len(patient) {
		t.Errorf("patience unlocked early: %v", got)
	}
}

// A slug this build does not recognise — a move retired from the catalog, or a row written
// before the Director existed — is not evidence of anything, so it breaks a run rather than
// extending it. It reaches here only defensively: store.RecentMoves returns beats, so an
// empty slug is no longer among them. That filtering is the fix for a run that was ALWAYS
// broken, at position zero, by the player's own line; this is the residue of the rule that
// made it so, kept because a stale slug still must not be counted as pressure.
func TestAnUnrecognisedSlugBreaksTheRun(t *testing.T) {
	for _, recent := range [][]string{
		{"", "inflict-a-cost", "separate-them"},
		{"a-move-that-was-retired", "inflict-a-cost", "separate-them"},
	} {
		hard := 0
		for _, slug := range AllowedMoves(bandMiss, recent, PaceEven) {
			if moveCatalog[slug].Hard {
				hard++
			}
		}
		if hard == 0 {
			t.Errorf("%q was counted as a hard beat", recent[0])
		}
	}
}

// The escalation rules are a preference. A Director handed an empty list has an empty grammar,
// which is a turn that cannot be narrated — so the rules yield before the turn does.
func TestThereIsAlwaysSomethingToDo(t *testing.T) {
	for _, band := range []string{bandNone, bandMiss, bandPartial, bandFull, "nonsense"} {
		for _, recent := range [][]string{
			nil,
			{"inflict-a-cost", "separate-them"},
			{QuietMove, QuietMove},
			{"inflict-a-cost", "separate-them", QuietMove, QuietMove},
		} {
			if got := AllowedMoves(band, recent, PaceEven); len(got) == 0 {
				t.Errorf("band %q after %v allows nothing", band, recent)
			}
		}
	}
}

// The allowed set becomes a grammar, and a grammar that reorders between identical turns makes
// two runs of the same campaign diverge in the prompt cache for no reason.
func TestTheAllowedSetIsStable(t *testing.T) {
	first := AllowedMoves(bandPartial, []string{QuietMove}, PaceEven)
	second := AllowedMoves(bandPartial, []string{QuietMove}, PaceEven)
	if !slices.Equal(first, second) {
		t.Errorf("%v != %v", first, second)
	}
	if !slices.IsSorted(first) {
		t.Errorf("not sorted: %v", first)
	}
}

func TestBandKeyCoversEveryOutcome(t *testing.T) {
	if got := BandKey(rules.Full, false); got != bandNone {
		t.Errorf("an unrolled turn has band %q", got)
	}
	for band, want := range map[rules.Band]string{
		rules.Miss: bandMiss, rules.Partial: bandPartial, rules.Full: bandFull,
	} {
		if got := BandKey(band, true); got != want {
			t.Errorf("BandKey(%v) = %q, want %q", band, got, want)
		}
	}
}

// English is the authority and other languages translate, exactly as for tags and traits: a
// move must not mean one thing in one language and something else in another.
func TestEveryMoveIsTranslatedAndPhrasedAsSomethingTheWorldDoes(t *testing.T) {
	for slug := range moveCatalog {
		es, ok := localizedMove(slug, "es")
		if !ok || es.Label == "" || es.Gloss == "" {
			t.Errorf("%q has no Spanish wording", slug)
		}
		if en, _ := localizedMove(slug, "en"); es.Gloss == en.Gloss {
			t.Errorf("%q is untranslated: %q", slug, es.Gloss)
		}
		// A gloss that tells the player what to do would fight silenceRule, which is the one
		// instruction in the Narrator's prompt under the most pressure.
		gloss := strings.ToLower(moveCatalog[slug].Gloss)
		for _, forbidden := range []string{"the player decides", "they run", "they flee", "they panic"} {
			if strings.Contains(gloss, forbidden) {
				t.Errorf("%q tells the player what they do: %q", slug, gloss)
			}
		}
	}
}

// Two entries in this catalog are things a PERSON does — an offer with a price is a sentence
// somebody says — and the Narrator may no longer write either. Marking them is what routes the
// move to the mouth that can make it instead of handing the room an instruction it must break
// a rule to follow.
func TestOnlySomeMovesNeedAMouth(t *testing.T) {
	if !VoicedMove("offer-a-deal-with-a-price") {
		t.Error("an offer with a price is not something the room can say")
	}
	if VoicedMove("take-away-their-footing") {
		t.Error("taking away the light needs nobody to speak")
	}
	// Unknown text is not voiced: the Narrator making an ordinary beat is the safe answer for
	// a slug no catalog recognises, exactly as narrate is the router's.
	if VoicedMove("") || VoicedMove("not-a-move") {
		t.Error("text outside the catalog was treated as somebody's line")
	}
}

// Every entry declares it, and the loader panics on anything else. A missing field defaulting
// to "world" would quietly hand the Narrator a move it is forbidden to make, and the symptom
// would be one flat beat rather than an error.
func TestEveryMoveDeclaresWhoMakesIt(t *testing.T) {
	voiced := 0
	for slug, m := range moveCatalog {
		if m.Voiced {
			voiced++
		}
		if m.Gloss == "" || m.Label == "" {
			t.Errorf("%s has no wording", slug)
		}
	}
	if voiced == 0 {
		t.Error("no move needs a person, so the routing this exists for can never fire")
	}
	if voiced == len(moveCatalog) {
		t.Error("every move needs a person, so the Narrator can never press on its own")
	}
}

// A voiced move offered on a beat with no responder is a beat nobody can make: the Narrator is
// forbidden and no character is being called on. Narrowing the grammar is the same discipline
// as the pacing rule's — unmakeable rather than merely unlikely.
func TestWorldMovesDropWhatNobodyCanSay(t *testing.T) {
	allowed := []string{"offer-a-deal-with-a-price", "take-away-their-footing", "put-someone-in-a-spot"}

	got := WorldMoves(allowed)
	for _, slug := range got {
		if VoicedMove(slug) {
			t.Errorf("%q survived the narrowing", slug)
		}
	}
	if len(got) != 1 || got[0] != "take-away-their-footing" {
		t.Errorf("WorldMoves = %v", got)
	}

	// Never nothing. A Director with an empty grammar is a turn that cannot be narrated, which
	// is the worse failure by a distance — the escalation rules already make the same trade.
	only := []string{"offer-a-deal-with-a-price"}
	if got := WorldMoves(only); len(got) != 1 {
		t.Errorf("narrowing emptied the set: %v", got)
	}
}
