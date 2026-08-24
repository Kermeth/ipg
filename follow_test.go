package main

import (
	"testing"

	"ipg/internal/store"
)

func places() []store.Place {
	return []store.Place{
		{ID: "a", Name: "The Drowned Crow"},
		{ID: "b", Name: "Salt Cellar"},
		{ID: "c", Name: "Ashfall Keep"},
		{ID: "d", Name: "The Deep Cellar"},
	}
}

func names(got []store.Place) []string {
	out := make([]string, 0, len(got))
	for _, p := range got {
		out = append(out, p.Name)
	}
	return out
}

// A whole name is the strongest evidence there is, so it is offered first. The cap is a
// prompt budget, and the place the beat actually named must not be the one that falls off the
// end of it.
func TestAWholeNameIsOfferedFirst(t *testing.T) {
	beat := "*Kes pushes through into the salt cellar, boots loud on the stone.*"
	got := names(placesNamedIn(beat, places(), "a", MaxDestinations))
	if len(got) == 0 || got[0] != "Salt Cellar" {
		t.Fatalf("got %v, want Salt Cellar first", got)
	}
}

// One word of a name stands in for the whole of it, because prose does not repeat proper
// nouns: a real Narrator sent down into the Salt Cellar wrote about "the cellar walls" and
// never used the name again, and a scan matching only whole names asked nothing at all.
//
// Both cellars are offered here and that is correct. The scan decides whether the question is
// worth a second; the model decides which room the paragraph is in.
func TestASingleWordStandsInForTheName(t *testing.T) {
	beat := "*The lamp light finds the far wall of the cellar, running with damp.*"
	got := names(placesNamedIn(beat, places(), "a", MaxDestinations))
	if len(got) != 2 {
		t.Fatalf("got %v, want both cellars", got)
	}
}

// Short words are excluded, and the length is what keeps the gate from firing on ordinary
// English. "Keep" is a verb before it is a fortress, and a campaign with a keep in it must not
// pay a call every time somebody is told to keep quiet.
func TestAShortWordIsNotEnough(t *testing.T) {
	beat := "*She tells him to keep quiet and pass the salt.*"
	if got := placesNamedIn(beat, places(), "a", MaxDestinations); len(got) != 0 {
		t.Fatalf("got %v, want nothing: keep and salt are words before they are places", names(got))
	}
}

// The scene it is already set in is never a candidate: the question this gate exists to raise
// is whether they LEFT, and offering the room they are standing in as somewhere they might
// have gone is a call with nothing to decide.
func TestTheRoomTheyAreInIsNeverOffered(t *testing.T) {
	beat := "*Kes looks around the Drowned Crow and sits back down.*"
	if got := placesNamedIn(beat, places(), "a", MaxDestinations); len(got) != 0 {
		t.Fatalf("got %v, want nothing worth asking about", names(got))
	}
}

// agents.Mentions bounds a match on both sides, so a name has to be a whole word: the scan
// must not find "Ashfall Keep" inside "keepsake", or the Crow inside a crowd.
func TestAMatchIsAWholeWord(t *testing.T) {
	beat := "*A crowd of keepsake-sellers blocks the lane.*"
	if got := placesNamedIn(beat, places(), "b", MaxDestinations); len(got) != 0 {
		t.Fatalf("got %v, want nothing: neither word is a place", names(got))
	}
}

// Whole names before half ones, whatever order the campaign holds them in.
func TestWholeNamesRankAboveSingleWords(t *testing.T) {
	beat := "*Down in the Deep Cellar the air turns cold.*"
	got := names(placesNamedIn(beat, places(), "a", MaxDestinations))
	if len(got) == 0 || got[0] != "The Deep Cellar" {
		t.Fatalf("got %v, want The Deep Cellar first", got)
	}
}

// Articles and case must not decide it. The map holds "The Drowned Crow" and prose says "the
// drowned crow", and a scan that missed that would leave the wayfinder unasked on exactly the
// beats it exists for.
func TestArticlesAndCaseDoNotHideAPlace(t *testing.T) {
	beat := "*They come back up to the drowned crow before dark.*"
	got := names(placesNamedIn(beat, places(), "b", MaxDestinations))
	if len(got) != 1 || got[0] != "The Drowned Crow" {
		t.Fatalf("got %v, want just The Drowned Crow", got)
	}
}

// The limit is a prompt budget, and a beat naming the whole map must not turn one question
// into a list.
func TestTheCandidateListIsCapped(t *testing.T) {
	beat := "Salt Cellar, Ashfall Keep, The Deep Cellar, The Drowned Crow."
	if got := placesNamedIn(beat, places(), "", 2); len(got) != 2 {
		t.Fatalf("got %d candidates, want 2", len(got))
	}
}

// A beat that names nowhere is the common case by a distance, and it must cost nothing at all:
// no candidates means followPlace returns before it reaches the model.
func TestAnOrdinaryBeatAsksNothing(t *testing.T) {
	beat := "*She sets the cup down and does not look up.* \"Then you already know.\""
	if got := placesNamedIn(beat, places(), "a", MaxDestinations); len(got) != 0 {
		t.Fatalf("got %v, want nothing", names(got))
	}
}
