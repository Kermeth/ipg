package inspire

import (
	"math/rand/v2"
	"testing"
)

func TestRollKeepsLockedRowsAndCoversEveryTable(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for range 200 {
		got := Roll(map[string]int{"want": 3, "voice": 999}, r)
		if len(got) != len(Tables) {
			t.Fatalf("%d traits, want %d", len(got), len(Tables))
		}
		for i, tr := range got {
			tb := Tables[i]
			if tr.Table != tb.ID || tr.Row < 0 || tr.Row >= len(tb.Rows) || tr.Text != tb.Rows[tr.Row] {
				t.Fatalf("bad trait %+v", tr)
			}
		}
		if got[1].Row != 3 {
			t.Fatalf("locked want rerolled: %+v", got[1])
		}
	}
}

func TestResolveDropsWhatIsNotATableRow(t *testing.T) {
	got := Resolve(map[string]int{"role": 0, "flaw": -1, "secret": 1000, "nope": 1})
	if len(got) != 1 || got[0].Table != "role" || got[0].Prompt() != "role: a disgraced soldier" {
		t.Fatalf("got %+v", got)
	}
}

func TestTablesAreUniqueAndShort(t *testing.T) {
	ids := map[string]bool{}
	for _, tb := range Tables {
		if ids[tb.ID] || len(tb.Rows) == 0 {
			t.Errorf("table %q repeated or empty", tb.ID)
		}
		ids[tb.ID] = true
		seen := map[string]bool{}
		for _, row := range tb.Rows {
			if seen[row] || len(row) > 60 {
				t.Errorf("%s: row %q repeated or too long", tb.ID, row)
			}
			seen[row] = true
		}
	}
}
