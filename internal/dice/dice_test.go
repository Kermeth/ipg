package dice

import (
	"strings"
	"testing"
)

func TestBands(t *testing.T) {
	for total, want := range map[int]string{2: Miss, 6: Miss, 7: Partial, 9: Partial, 10: Hit, 14: Hit} {
		if got := BandOf(total); got != want {
			t.Errorf("BandOf(%d) = %s", total, got)
		}
	}
}

func TestRollIsDeterministicAndFair(t *testing.T) {
	if Roll(42, 7, 0) != Roll(42, 7, 0) {
		t.Fatal("same inputs rolled differently")
	}
	if Roll(42, 7, 0) == Roll(42, 7, 1) && Roll(42, 8, 0) == Roll(42, 9, 0) && Roll(43, 7, 0) == Roll(44, 7, 0) {
		t.Error("inputs do not change the roll")
	}
	var faces [7]int
	for i := range 6000 {
		d := Roll(99, i, 0)
		faces[d[0]]++
		faces[d[1]]++
	}
	for f := 1; f <= 6; f++ {
		if faces[f] < 1800 || faces[f] > 2200 {
			t.Errorf("face %d came up %d times of 12000", f, faces[f])
		}
	}
}

func TestCheckModifierIsCapped(t *testing.T) {
	c := NewCheck("Aria", "climb", "HARD", []string{"climbing", "Strong", "agile", "ropes", "x"},
		[]string{"climbing", "strong", "agile"}, []string{"afraid of heights"})
	// hard -1, three strengths capped at +2.
	if c.Modifier != 1 || c.Difficulty != "hard" || len(c.Parts) != 4 {
		t.Errorf("check = %+v", c)
	}
	c = NewCheck("Odo", "lie", "sneaky", []string{"lies"}, nil, []string{"lies badly"})
	if c.Modifier != -1 || c.Difficulty != "normal" {
		t.Errorf("weakness = %+v", c)
	}
}

func TestLineAndOdds(t *testing.T) {
	r := Result{Check: Check{Who: "Aria", Action: "pick the lock", Difficulty: "hard", Modifier: -1}, Dice: [2]int{4, 3}, Total: 6, Band: Miss}
	if got := r.Line(); got != "[🎲 Aria — pick the lock (hard): 4 + 3 (−1) = 6, failure]" {
		t.Errorf("line = %q", got)
	}
	// 2d6+0: 10+ is 6/36, 7-9 is 15/36, 6- is 15/36.
	if o := OddsFor(0); o != (Odds{Hit: 17, Partial: 42, Miss: 41}) {
		t.Errorf("odds = %+v", o)
	}
	if o := OddsFor(3); o.Hit+o.Partial+o.Miss != 100 || o.Hit < 50 {
		t.Errorf("odds at +3 = %+v", o)
	}
}

func TestSplitMarker(t *testing.T) {
	text := "*Aria eyes the lock.* \"Easy.\"\n\n[[roll: Aria | pick the lock | Hard | lockpicking, nimble fingers]] and then more"
	before, m, ok := Split(text)
	if !ok || before != "*Aria eyes the lock.* \"Easy.\"" || m.Who != "Aria" || m.Action != "pick the lock" || m.Difficulty != "hard" || len(m.Tags) != 2 {
		t.Errorf("split = %q %+v %v", before, m, ok)
	}
	// The stop sequence ate the closing brackets.
	before, m, ok = Split("He swings. [[ROLL: Odo | hit the bandit")
	if !ok || before != "He swings." || m.Who != "Odo" || m.Difficulty != "" {
		t.Errorf("unclosed = %q %+v %v", before, m, ok)
	}
	if _, _, ok := Split("No dice [here]."); ok {
		t.Error("found a marker in plain text")
	}
	if !Unfinished("He swings. [[ro") || Unfinished("done [[roll: a]] x") || Unfinished("plain") {
		t.Error("Unfinished misjudged")
	}
	if got := Strip("A [[roll: x | y]] B [[roll: z"); got != "A  B" {
		t.Errorf("strip = %q", got)
	}
}

func TestParseRollLine(t *testing.T) {
	for _, mod := range []int{-1, 0, 2} {
		r := Resolve(Check{Who: "Aria Vane", Action: "pick the lock (quietly)", Difficulty: "hard", Modifier: mod}, 7, 3, 0)
		who, action, band, ok := ParseRollLine(r.Line())
		if !ok || who != "Aria Vane" || action != "pick the lock (quietly)" || band != r.Band {
			t.Errorf("%q read as %q %q %q %v", r.Line(), who, action, band, ok)
		}
	}
	if _, _, _, ok := ParseRollLine(BackOffLine("Aria", "jump")); ok {
		t.Error("a backed-off roll read as a roll")
	}
}

// A Spanish story's roll line is worded in Spanish and reads back the same.
func TestSpanishRollLine(t *testing.T) {
	for _, mod := range []int{-3, 0, 3} {
		r := Resolve(Check{Who: "Aria", Action: "forzar la cerradura", Difficulty: "hard", Modifier: mod}, 7, 3, 0)
		line := r.LineIn("Spanish")
		if !strings.Contains(line, "(difícil)") || !strings.HasSuffix(line, ", "+spanishLabel[r.Band]+"]") {
			t.Errorf("not Spanish: %q", line)
		}
		who, action, band, ok := ParseRollLine(line)
		if !ok || who != "Aria" || action != "forzar la cerradura" || band != r.Band {
			t.Errorf("%q read as %q %q %q %v", line, who, action, band, ok)
		}
	}
	if got := BackOffLineIn("Aria", "saltar", "Spanish"); got != "[🎲 Aria se echa atrás: saltar]" {
		t.Errorf("back off = %q", got)
	}
	if _, _, _, ok := ParseRollLine(BackOffLineIn("Aria", "saltar", "Spanish")); ok {
		t.Error("a backed-off roll read as a roll")
	}
}
