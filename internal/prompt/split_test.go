package prompt

import (
	"strings"
	"testing"
)

func TestParseSplit(t *testing.T) {
	yes := func(names ...string) string {
		var b strings.Builder
		for i, n := range names {
			if i > 0 {
				b.WriteString(",")
			}
			b.WriteString(`{"name": "` + n + `", "plays": "yes"}`)
		}
		return `{"people": [` + b.String() + `]}`
	}
	got := ParseSplit(yes("Rhea", "{{user}}", "Narrator", "rhea", "Ivy - The Younger", "the woman who runs the inn on the corner", ""), "Twins")
	if strings.Join(got, ",") != "Rhea,Ivy" {
		t.Errorf("split = %v", got)
	}
	got = ParseSplit(`{"people": [{"name": "Rhea", "plays": "yes"}, {"name": "Marcus", "plays": "no"}, {"name": "Ivy", "plays": "yes"}]}`, "")
	if strings.Join(got, ",") != "Rhea,Ivy" {
		t.Errorf("plays no kept: %v", got)
	}
	if got := ParseSplit(`I think there are two.`, ""); got != nil {
		t.Errorf("prose = %v", got)
	}
	if got := ParseSplit(yes("A", "B", "C", "D", "E", "F", "G"), ""); len(got) != MaxSplit {
		t.Errorf("cap = %v", got)
	}
	if got := ParseSplit(`{"people": [{"name": "Rhea", "plays": "yes"}, {"name": "Iv`, ""); strings.Join(got, ",") != "Rhea" {
		t.Errorf("truncated = %v", got)
	}
	// A card named after one of them is their card; a title naming several is not.
	if got := ParseSplit(yes("Alise", "Marcus", "Kervin"), "Alise - Betrayed In The Dungeon"); strings.Join(got, ",") != "Alise" {
		t.Errorf("solo title = %v", got)
	}
	if got := ParseSplit(yes("Rhea", "Ivy"), "Rhea & Ivy"); len(got) != 2 {
		t.Errorf("joint title = %v", got)
	}
}

func TestBuildSplitReadsTheGreeting(t *testing.T) {
	msgs, grammar := BuildSplit(SplitInput{Name: "Twins", Description: "Two witches.", FirstMes: strings.Repeat("x", 3000)})
	if !strings.Contains(msgs[1].Content, "First message:") || len(msgs[1].Content) > 2000 || !strings.Contains(grammar, `"\"people\":"`) {
		t.Errorf("split call:\n%s\n%s", msgs[1].Content, grammar)
	}
}
