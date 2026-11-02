package lore

import (
	"strings"
	"testing"
)

func count(s string) int { return len(s) / 4 }

func TestMatching(t *testing.T) {
	cases := []struct {
		e    Entry
		text string
		want bool
	}{
		{Entry{Keys: []string{"Ana"}, WholeWords: true}, "Mariana waves.", false},
		{Entry{Keys: []string{"Ana"}, WholeWords: true}, "ana waves.", true},
		{Entry{Keys: []string{"Ana"}, WholeWords: true, CaseSensitive: true}, "ana waves.", false},
		{Entry{Keys: []string{"año"}, WholeWords: true}, "Feliz Año nuevo", true},
		{Entry{Keys: []string{"dragon"}}, "dragonfly", true},
		{Entry{Keys: []string{"/drag(on|ons)\\b/i"}}, "Two DRAGONS!", true},
		{Entry{Keys: []string{"/([/"}}, "anything", false}, // a bad pattern matches nothing
		{Entry{Keys: []string{"king"}, SecondaryKeys: []string{"crown", "throne"}, Logic: AndAny, WholeWords: true}, "the king's crown", true},
		{Entry{Keys: []string{"king"}, SecondaryKeys: []string{"crown", "throne"}, Logic: AndAll, WholeWords: true}, "the king's crown", false},
		{Entry{Keys: []string{"king"}, SecondaryKeys: []string{"crown"}, Logic: NotAny, WholeWords: true}, "the king's crown", false},
		{Entry{Keys: []string{"king"}, SecondaryKeys: []string{"crown", "throne"}, Logic: NotAll, WholeWords: true}, "the king's crown", true},
	}
	for i, c := range cases {
		if _, got := Matches(c.e, c.text); got != c.want {
			t.Errorf("case %d: Matches(%+v, %q) = %v", i, c.e, c.text, got)
		}
	}
}

func TestActivateOrdersAndBudgets(t *testing.T) {
	entries := []Entry{
		{ID: "a", Keys: []string{"tower"}, Content: strings.Repeat("A", 40), Order: 10, Position: Before},
		{ID: "b", Keys: []string{"tower"}, Content: strings.Repeat("B", 40), Order: 50, Position: After},
		{ID: "c", Constant: true, Content: strings.Repeat("C", 40), Order: 1},
		{ID: "d", Keys: []string{"moon"}, Content: "D", Order: 5},
		{ID: "e", Keys: []string{"sea"}, Content: strings.Repeat("E", 8), Order: 99},
	}
	// Long entries cost 11 and e costs 3. Budget 25: the constant first, then by order: e (99)
	// and b (50) fit, a (10) does not. Survivors are written in ascending order.
	res := Activate(entries, "They climb the tower.", map[string]bool{"e": true}, 25, count)
	if res.Before != strings.Repeat("C", 40)+"\n\n"+strings.Repeat("E", 8) || res.After != strings.Repeat("B", 40) {
		t.Errorf("before %q after %q", res.Before, res.After)
	}
	reasons := map[string]string{}
	dropped := map[string]bool{}
	for _, h := range res.Hits {
		reasons[h.ID] = h.Reason
		dropped[h.ID] = h.Dropped
	}
	if reasons["c"] != ReasonConstant || reasons["b"] != ReasonKey || reasons["e"] != ReasonMeaning || reasons["d"] != "" {
		t.Errorf("reasons = %v", reasons)
	}
	if !dropped["a"] || dropped["b"] || dropped["e"] {
		t.Errorf("dropped = %v", dropped)
	}
}

func TestParseWorldInfo(t *testing.T) {
	wi := `{"name":"Varra Lore","entries":{
		"1":{"uid":1,"key":["Sunstone"," relic "],"keysecondary":["temple"],"selective":true,"selectiveLogic":3,
		     "comment":"The Sunstone","content":"A relic of the sun god.","order":200,"position":1,"caseSensitive":null,"matchWholeWords":null},
		"0":{"uid":0,"key":["Varra"],"content":"A trade kingdom.","constant":true,"position":4,"useProbability":true,"probability":50},
		"2":{"uid":2,"key":["empty"],"content":"  ","disable":true}}}`
	b, err := Parse([]byte(wi), "file")
	if err != nil {
		t.Fatal(err)
	}
	if b.Name != "Varra Lore" || len(b.Entries) != 2 {
		t.Fatalf("book = %+v", b)
	}
	varra, sun := b.Entries[0], b.Entries[1]
	if !varra.Constant || varra.Position != After || varra.Order != 100 {
		t.Errorf("varra = %+v", varra)
	}
	if sun.Title != "The Sunstone" || len(sun.Keys) != 2 || sun.Keys[1] != "relic" || sun.Logic != AndAll ||
		sun.Position != After || sun.Order != 200 || !sun.WholeWords || sun.CaseSensitive {
		t.Errorf("sunstone = %+v", sun)
	}
	codes := map[string]int{}
	for _, w := range b.Warnings {
		codes[w.Code] = w.Count
	}
	if codes[WarnPositions] != 1 || codes[WarnProbability] != 1 || codes[WarnSkipped] != 1 {
		t.Errorf("warnings = %+v", b.Warnings)
	}
}

func TestParseCharacterBook(t *testing.T) {
	cb := `{"entries":[{"keys":["Odo"],"content":"Odo owes the guild.","enabled":true,"insertion_order":5,
		"position":"after_char","selective":false,"secondary_keys":["x"],"comment":"Odo's debt"},
		{"keys":["Mira"],"content":"Mira is a spy.","enabled":false,"extensions":{"position":0,"selectiveLogic":2,"vectorized":true}}]}`
	b, err := Parse([]byte(cb), "Odo's book")
	if err != nil {
		t.Fatal(err)
	}
	if b.Name != "Odo's book" || len(b.Entries) != 2 {
		t.Fatalf("book = %+v", b)
	}
	o, m := b.Entries[0], b.Entries[1]
	if o.Position != After || o.Order != 5 || len(o.SecondaryKeys) != 0 || o.Title != "Odo's debt" || !o.Enabled {
		t.Errorf("odo = %+v", o)
	}
	if m.Position != Before || m.Logic != NotAny || m.Enabled || !m.Semantic {
		t.Errorf("mira = %+v", m)
	}
	if _, err := Parse([]byte(`{"name":"a card"}`), ""); err != ErrNotALorebook {
		t.Errorf("not a lorebook: %v", err)
	}
}
