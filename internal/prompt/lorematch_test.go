package prompt

import (
	"strings"
	"testing"
)

func loreFixture() []LoreName {
	return []LoreName{
		{ID: "e1", Title: "Orc Village", Names: []string{"Orc Village", "orc camp"}, Gist: "A camp of the red clans."},
		{ID: "e2", Title: "The Grey Marsh", Names: []string{"The Grey Marsh", "Grey Marsh"}, Gist: "Reeds and fog."},
		{ID: "e3", Title: "Orcs", Names: []string{"Orcs", "orc"}, Gist: "A proud people of the north."},
		{ID: "e4", Title: "Harrow Castle", Names: []string{"Harrow Castle"}, Gist: "The lord's seat."},
		{ID: "e5", Title: "Town of Harrow", Names: []string{"Town of Harrow", "Harrow"}, Gist: "A market town."},
	}
}

func TestLoreCandidatesByName(t *testing.T) {
	es := loreFixture()
	if exact, _ := LoreCandidates("Grey Marsh", es, 3); exact != 1 {
		t.Errorf("exact by key: %d", exact)
	}
	exact, cands := LoreCandidates("Oro Village", es, 3)
	if exact != -1 || len(cands) == 0 || cands[0] != 0 {
		t.Errorf("near spelling: %d %v", exact, cands)
	}
	// "castle" alone never makes a candidate; "harrow" does.
	_, cands = LoreCandidates("Harrow Keep", es, 3)
	if len(cands) != 2 {
		t.Errorf("harrow keep: %v", cands)
	}
	if _, cands := LoreCandidates("Dion Castle", es, 3); len(cands) != 0 {
		t.Errorf("a shared generic word made candidates: %v", cands)
	}
}

func TestBuildAndParseLoreMatch(t *testing.T) {
	es := loreFixture()
	in := LoreMatchInput{Places: []LoreMatchPlace{
		{Name: "Oro Village", Candidates: []LoreName{es[0], es[2]}},
		{Name: "Harrow Keep", Candidates: []LoreName{es[4], es[3]}},
		{Name: "Lonely Hill"},
	}}
	msgs, g := BuildLoreMatch(in)
	if g == "" || !strings.Contains(msgs[1].Content, "P1: Oro Village") || !strings.Contains(msgs[1].Content, "E3: Town of Harrow") {
		t.Fatalf("prompt:\n%s", msgs[1].Content)
	}
	got, err := ParseLoreMatch(`{"matches": [
		{"place": "P1", "entry": "E1", "name": "orc village"},
		{"place": "P2", "entry": "E1", "name": "Orc Village"},
		{"place": "P1", "entry": "none", "name": "x"},
		{"place": "P3", "entry": "none", "name": "Lonely Hill"}]}`, in)
	if err != nil {
		t.Fatal(err)
	}
	want := []LoreMatchResult{
		{Place: 0, Entry: "e1", Name: "Orc Village"}, // the entry's own spelling
		{Place: 1, Entry: "", Name: "Harrow Keep"},   // E1 is another place's candidate
		{Place: 2, Entry: "", Name: "Lonely Hill"},
	}
	if len(got) != len(want) {
		t.Fatalf("%+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("%d: %+v, want %+v", i, got[i], want[i])
		}
	}
	// A spelling the lore does not use is not taken.
	got, _ = ParseLoreMatch(`{"matches": [{"place": "P1", "entry": "E1", "name": "Orkish Village"}]}`, in)
	if len(got) != 1 || got[0].Entry != "e1" || got[0].Name != "Oro Village" {
		t.Errorf("invented spelling: %+v", got)
	}
	if _, err := ParseLoreMatch("no idea", in); err == nil {
		t.Error("prose taken for an answer")
	}
}
