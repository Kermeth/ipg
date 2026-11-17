package prompt

import (
	"strings"
	"testing"
)

func TestParseTidyCleansAndCaps(t *testing.T) {
	answer := "```json\n{\"description\": \"Who: Niko, 19.\n\n\n  Look: freckles. \", \"personality\": \" Rash. \"," +
		" \"core\": \"F-rank  sorceress;\nloud\", \"strengths\": [\"spellcasting\", \"Spellcasting\", \"\", \"nerve\", \"a\", \"b\", \"c\"]," +
		" \"weaknesses\": [\"\\\"reckless\\\"\"], \"examples\": [\"Quest complete!\"], \"outfit\": \"patched  cloak\"," +
		" \"inventory\": [\"5 coppers\"], \"backstory\": [{\"text\": \"She learned from a herbalist.\", \"importance\": 14}, {\"text\": \" \", \"importance\": 3}]}\n```"
	td, err := ParseTidy(answer)
	if err != nil {
		t.Fatal(err)
	}
	if td.Description != "Who: Niko, 19.\n\nLook: freckles." {
		t.Errorf("description = %q", td.Description)
	}
	if td.Core != "F-rank sorceress; loud" || td.Personality != "Rash." || td.Outfit != "patched cloak" {
		t.Errorf("core %q, personality %q, outfit %q", td.Core, td.Personality, td.Outfit)
	}
	if strings.Join(td.Strengths, ",") != "spellcasting,nerve,a,b" || strings.Join(td.Weaknesses, ",") != "reckless" {
		t.Errorf("tags = %v / %v", td.Strengths, td.Weaknesses)
	}
	if len(td.Backstory) != 1 || td.Backstory[0].Importance != 10 {
		t.Errorf("backstory = %+v", td.Backstory)
	}
}

func TestParseTidyRecoversTruncation(t *testing.T) {
	td, err := ParseTidy(`{"description": "Who: Niko.", "personality": "Rash.", "core": "sorceress", "strengths": ["nerve"`)
	if err != nil || td.Description != "Who: Niko." || len(td.Strengths) != 1 {
		t.Fatalf("td = %+v, err = %v", td, err)
	}
	if _, err := ParseTidy(`{"personality": "Rash."}`); err == nil {
		t.Error("an answer without a description was accepted")
	}
	if _, err := ParseTidy("I cannot do that."); err == nil {
		t.Error("prose was accepted")
	}
}

func TestBuildTidyCarriesTheCard(t *testing.T) {
	msgs, grammar := BuildTidy(TidyInput{WorldName: "Aden", Name: "Niko", Description: "A sorceress.", Scenario: "A guild hall."})
	if len(msgs) != 2 || !strings.Contains(msgs[1].Content, "A sorceress.") || !strings.Contains(msgs[1].Content, "A guild hall.") {
		t.Fatalf("msgs = %+v", msgs)
	}
	if !strings.Contains(grammar, `\"backstory\":`) {
		t.Error("grammar does not ask for backstory")
	}
}

func TestCoreSkipsCardHeaders(t *testing.T) {
	desc := "# Niko (19)\nMegumin (Konosuba) + Luz Noceda (Owl House) | Adventurer-Sorceress, F-rank\n" +
		"\"Wait, I know what I'm doing!\"\n\nfemale | het | human\n---\nA wandering sorceress of the guild. She is broke."
	got := CoreOf(Character{Name: "Niko", Description: desc}, func(s string) string { return s })
	if got != "A wandering sorceress of the guild." {
		t.Errorf("core = %q", got)
	}
	// Nothing but header lines: the old behaviour, rather than nothing.
	if got := firstSentence("# Niko"); got != "# Niko" {
		t.Errorf("header only = %q", got)
	}
}

func TestParseTidyKeepsWorldLore(t *testing.T) {
	td, err := ParseTidy(`{"description": "Who: Niko.", "lore": [
		{"title": " Adventurer's  Guild ", "keys": [], "content": "Ranks run F to S."},
		{"title": "", "keys": ["x"], "content": "No title."},
		{"title": "Magic", "keys": ["runes", "Runes", "magic"], "content": ""}]}`)
	if err != nil {
		t.Fatal(err)
	}
	if len(td.Lore) != 1 || td.Lore[0].Title != "Adventurer's Guild" || td.Lore[0].Keys[0] != "Adventurer's Guild" {
		t.Errorf("lore = %+v", td.Lore)
	}
}

func TestExamplesFollowTheReplyFormat(t *testing.T) {
	block := strings.Join([]string{
		`Niko: BEAUTIFUL!`,
		`You: Hello.`,
		`Niko: *She waves.* "Hi!" and then she sits`,
		`The fire crackles.`,
	}, "NL")
	want := strings.Join([]string{
		`Niko: "BEAUTIFUL!"`,
		`You: "Hello."`,
		`Niko: *She waves.* "Hi!" *and then she sits*`,
		`*The fire crackles.*`,
	}, "NL")
	nl := func(s string) string { return strings.ReplaceAll(s, "NL", string(rune(10))) }
	got := formatExample(nl(block))
	if got != nl(want) {
		t.Errorf("formatExample gave %q, want %q", got, nl(want))
	}
	if formatExample(got) != got {
		t.Error("formatting examples twice changed them")
	}
	if s := dialogueExamples(nl("<START>NLNiko: Hi."), "Niko", false); !strings.Contains(s, "Niko: Hi.") {
		t.Errorf("formatted with the rule off: %s", s)
	}
}

// A local model copied each episode's importance into its text as a bare "(7)" when
// inventing Mother Sedge; the note goes, a number that belongs to the sentence stays.
func TestParseTidyDropsCopiedImportance(t *testing.T) {
	td, err := ParseTidy(`{"description": "Who: Sedge.", "backstory": [` +
		`{"text": "She witnessed the first boat disappearance and kept silent. (7)", "importance": 7},` +
		`{"text": "She fled into the marsh. (Importance: 9)", "importance": 9},` +
		`{"text": "She navigated ships for 30 years (9/10)", "importance": 9},` +
		`{"text": "She was born in the year of the flood (1453)", "importance": 3}]}`)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"She witnessed the first boat disappearance and kept silent.",
		"She fled into the marsh.",
		"She navigated ships for 30 years",
		"She was born in the year of the flood (1453)",
	}
	for i, w := range want {
		if i >= len(td.Backstory) || td.Backstory[i].Text != w {
			t.Fatalf("backstory = %+v, want %q at %d", td.Backstory, w, i)
		}
	}
}
