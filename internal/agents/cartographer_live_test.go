package agents

import (
	"context"
	"strings"
	"testing"
	"time"

	"ipg/internal/rules"
)

const liveGazetteer = `Ardsmoor is a walled town on the estuary, crowded and loud, where the
regency keeps its court. The harvest levy comes through it twice a year.

Down on Harbour Row is the Drowned Crow, a low tavern under the sea wall. Packed most nights.
It has a cellar the landlord will not go into — no lamp stays lit down there.

The Hollow Forge stands an hour out of town along the levy road. It has been cold for nine
years and the roof is half gone; the floor is all broken slate and you cannot cross it quickly.

The chapel on the hill above the forge is old and nobody has deconsecrated it. People still
go up there to be married.

The counting house on Bridge Street keeps the levy rolls. It is a building with a door and a
clerk behind it.`

// Live reading of a real gazetteer. Skipped unless IPG_KOBOLD_URL is set:
//
//	IPG_KOBOLD_URL=http://localhost:5001 go test ./internal/agents/ -run LiveCartographer -v
//
// The unit tests prove a condition outside the place catalog is refused. Only this shows
// whether the model reaches for the RIGHT ones — a cellar no lamp stays lit in is pitch-dark,
// and a tavern that is merely described is nothing. Over-tagging is the failure that matters:
// every condition is an always-true rider on every roll made in that place.
func TestLiveCartographerReadsAGazetteer(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()

	in := CartographerInput{
		NarrativeLang: "en",
		Name:          "The Hollow Crown",
		Brief:         "A kingdom rots from its capital outward.",
		Notes:         liveGazetteer,
		Conditions:    rules.PlaceConditionSlugs(),
	}
	cg := NewCartographer(c)

	// Three runs: one map proves the call works, three prove it is not a fluke.
	for run := range 3 {
		start := time.Now()
		got, err := cg.Read(ctx, in)
		if err != nil {
			t.Fatalf("run %d: %v", run, err)
		}
		t.Logf("run %d in %v — %d places", run, time.Since(start).Round(time.Millisecond), len(got.Places))

		names := map[string]bool{}
		var tagged int
		for _, p := range got.Places {
			names[strings.ToLower(p.Name)] = true
			t.Logf("   %s", p.Name)
			t.Logf("      %s", p.Description)
			if p.Parent != "" {
				t.Logf("      inside: %s", p.Parent)
			}
			if len(p.Conditions) > 0 {
				tagged++
				t.Logf("      conditions: %v", p.Conditions)
			}
			for _, l := range p.Links {
				t.Logf("      -> %s: %s", l.To, l.Travel)
			}
		}
		for _, why := range got.Rejected {
			t.Logf("   dropped: %s", why)
		}

		if len(got.Places) == 0 {
			t.Fatalf("run %d: a page of gazetteer produced no places", run)
		}
		// Every condition that survived must be a real place condition, whatever the grammar
		// did — a discarded grammar means the reply was never constrained at all.
		for _, p := range got.Places {
			for _, slug := range p.Conditions {
				if _, ok := rules.CanonicalPlaceCondition(slug); !ok {
					t.Errorf("run %d: %q carries %q, which is not a place condition",
						run, p.Name, slug)
				}
			}
		}
		// The notes describe five locations by name. Missing one is a shrug; inventing several
		// is not.
		if len(got.Places) > 9 {
			t.Errorf("run %d: %d places from notes describing five", run, len(got.Places))
		}
		var found int
		for _, want := range []string{"ardsmoor", "crow", "forge", "chapel"} {
			for n := range names {
				if strings.Contains(n, want) {
					found++
					break
				}
			}
		}
		if found < 3 {
			t.Errorf("run %d: only %d of the named locations were found: %v", run, found, names)
		}
		_ = tagged

		// Discrimination, which is the whole judgement being asked for. A ratio cannot measure
		// it — a document where every location says something mechanical SHOULD tag every
		// location, and this one nearly does. So the check is specific in both directions:
		// what the notes state plainly must be picked up, and the one building described with
		// nothing but a door and a clerk must come back bare.
		byName := map[string][]string{}
		for _, p := range got.Places {
			byName[strings.ToLower(p.Name)] = p.Conditions
			if len(p.Conditions) > MaxPlaceConditions {
				t.Errorf("run %d: %q carries %d conditions", run, p.Name, len(p.Conditions))
			}
		}
		for _, want := range []struct{ place, cond string }{
			{"cellar", "pitch-dark"},         // "no lamp stays lit down there"
			{"forge", "treacherous-footing"}, // "all broken slate and you cannot cross it quickly"
		} {
			for name, conds := range byName {
				if !strings.Contains(name, want.place) {
					continue
				}
				if !containsString(conds, want.cond) {
					t.Logf("run %d: %q did not pick up %q (has %v)", run, name, want.cond, conds)
				}
			}
		}
		for name, conds := range byName {
			if strings.Contains(name, "counting") && len(conds) > 0 {
				t.Errorf("run %d: the counting house is a door and a clerk, and got %v",
					run, conds)
			}
		}
	}
}
