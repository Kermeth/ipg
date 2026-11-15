package inspire

import (
	"math/rand/v2"
	"slices"
	"testing"
)

func TestRollKeepsLockedRowsAndCoversEveryTable(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for range 200 {
		got := Roll(map[string]int{"want": 3, "voice": 999}, "", r)
		if len(got) != len(Tables) {
			t.Fatalf("%d traits, want %d", len(got), len(Tables))
		}
		for i, tr := range got {
			tb := Tables[i]
			if tr.Table != tb.ID || tr.Row < 0 || tr.Row >= len(tb.Rows) || tr.Text != tb.Rows[tr.Row].Text {
				t.Fatalf("bad trait %+v", tr)
			}
		}
		if got[1].Row != 3 {
			t.Fatalf("locked want rerolled: %+v", got[1])
		}
	}
}

func TestRollDrawsOnlyRowsThatFitTheSetting(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	for _, setting := range append([]string{""}, Settings...) {
		seen := map[string]bool{}
		for range 400 {
			for _, tr := range Roll(nil, setting, r) {
				row := Tables[slices.IndexFunc(Tables, func(tb Table) bool { return tb.ID == tr.Table })].Rows[tr.Row]
				if !row.Fits(setting) {
					t.Fatalf("%q rolled %q, which is for %v", setting, row.Text, row.In)
				}
				if len(row.In) > 0 {
					seen[tr.Table] = true
				}
			}
		}
		// A chosen setting gets its own roles, not only the rows for any world.
		if setting != "" && !seen["role"] {
			t.Errorf("%q never rolled a role of its own", setting)
		}
	}
	// A locked row stays even when it does not fit.
	if got := Roll(map[string]int{"role": 2}, Modern, r); got[0].Text != "a temple acolyte" {
		t.Errorf("locked fantasy role in a modern roll: %+v", got[0])
	}
}

func TestEveryTableHasRowsForEverySetting(t *testing.T) {
	for _, tb := range Tables {
		for _, s := range append([]string{""}, Settings...) {
			n := 0
			for _, row := range tb.Rows {
				if row.Fits(s) {
					n++
				}
			}
			if n < 8 {
				t.Errorf("%s has %d rows for %q", tb.ID, n, s)
			}
		}
	}
}

func TestGuessReadsTheSetting(t *testing.T) {
	cases := map[string]string{
		"A harsh mountain kingdom of salt mines, knights and old magic.":                 Fantasy,
		"Neo-Tokyo, a rain-soaked city of corporations, cops and smartphones.":           Modern,
		"A mining colony on the far side of the galaxy, run by androids and a megacorp.": SciFi,
		"A drowned port.":       "",
		"A city with a castle.": "",
		"Un reino de caravanas, lagos y reliquias antiguas, donde la magia se paga cara.":               Fantasy,
		"Neo-Tokio, una ciudad empapada de lluvia, de corporaciones, policía corrupta y móviles.":       Modern,
		"Una colonia minera al otro lado de la galaxia, gobernada por androides y una megacorporación.": SciFi,
		"Un puerto ahogado.": "",
	}
	for text, want := range cases {
		if got := Guess(text); got != want {
			t.Errorf("Guess(%q) = %q, want %q", text, got, want)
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
			if seen[row.Text] || len(row.Text) > 60 {
				t.Errorf("%s: row %q repeated or too long", tb.ID, row.Text)
			}
			seen[row.Text] = true
			for _, s := range row.In {
				if !ValidSetting(s) || s == "" {
					t.Errorf("%s: row %q has setting %q", tb.ID, row.Text, s)
				}
			}
		}
	}
}
