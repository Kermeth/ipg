package prompt

import (
	"strings"
	"testing"
)

func conceiveIn() ConceiveInput {
	return ConceiveInput{WorldName: "Saltmarsh", PlayerName: "Aria", Idea: "a baker",
		Cast: []OpeningChar{{Name: "Odo Brask", Core: "the barkeep"}}}
}

func TestParseConceiveReadsACard(t *testing.T) {
	answer := `{"name":"Bastian Thorne","description":"Who: a baker.\nLook: floury.","personality":"Quiet.","core":"the baker; stoic",` +
		`"strengths":["endurance"],"weaknesses":["bad knees"],"examples":["*Kneads.* \"Bread waits.\""],"outfit":"an apron",` +
		`"inventory":["a peel"],"backstory":[{"text":"Lost his estate. (Importance: 8)","importance":8}],` +
		`"lore":[{"title":"X","keys":["x"],"content":"y"}],` +
		`"bonds":[{"with":"Odo","bond":"drinking friend","closeness":3},{"with":"you","bond":"saved him","closeness":2},` +
		`{"with":"Bastian","bond":"himself","closeness":5},{"with":"Mara","bond":"sister","closeness":4},{"with":"Jon","bond":"rival","closeness":-2}]}`
	c, err := ParseConceive(answer, conceiveIn())
	if err != nil {
		t.Fatal(err)
	}
	if c.Name != "Bastian Thorne" || !strings.HasPrefix(c.Description, "Who: a baker.") || len(c.Lore) != 0 {
		t.Errorf("card = %+v", c)
	}
	if len(c.Backstory) != 1 || c.Backstory[0].Text != "Lost his estate." {
		t.Errorf("past = %+v", c.Backstory)
	}
	// The bond to himself goes, the player becomes {{user}}, and at most three stay.
	if len(c.Bonds) != MaxConceiveBonds || c.Bonds[1].With != "{{user}}" || c.Bonds[2].With != "Mara" {
		t.Errorf("bonds = %+v", c.Bonds)
	}
}

func TestParseConceiveNamesNobodyTwice(t *testing.T) {
	in := conceiveIn()
	c, err := ParseConceive(`{"name":"Odo","description":"Who: a baker."}`, in)
	if err != nil || c.Name != "" {
		t.Errorf("a cast name was kept: %+v, %v", c, err)
	}
	c, _ = ParseConceive(`{"name":"Aria","description":"Who: a baker."}`, in)
	if c.Name != "" {
		t.Errorf("the player's name was kept: %q", c.Name)
	}
	in.Name = "Wren"
	c, _ = ParseConceive(`{"name":"Bastian","description":"Who: a baker."}`, in)
	if c.Name != "Wren" {
		t.Errorf("the wished name lost: %q", c.Name)
	}
}

func TestParseConceiveRecoversATruncatedAnswer(t *testing.T) {
	c, err := ParseConceive(`{"name":"Bastian","description":"Who: a baker.","personality":"Qui`, conceiveIn())
	if err != nil || c.Name != "Bastian" || c.Description != "Who: a baker." {
		t.Errorf("card = %+v, %v", c, err)
	}
	if _, err := ParseConceive(`I cannot do that.`, conceiveIn()); err == nil {
		t.Error("prose was accepted")
	}
}

func TestBuildConceiveCarriesTheChoices(t *testing.T) {
	in := conceiveIn()
	in.Traits = []string{"wants: to be forgiven"}
	in.Place = "The Gilded Eel"
	in.BondTo, in.Bond = "Odo Brask", "his old squire"
	in.Lore = "The Lantern Guild controls the smugglers."
	msgs, g := BuildConceive(in)
	u := msgs[1].Content
	for _, want := range []string{"The idea: a baker", "- wants: to be forgiven", "at: The Gilded Eel", "tie with Odo Brask: his old squire", "Lantern Guild", "- Odo Brask: the barkeep"} {
		if !strings.Contains(u, want) {
			t.Errorf("user message lacks %q:\n%s", want, u)
		}
	}
	if !strings.HasPrefix(msgs[0].Content, ConceiveTask) || !strings.Contains(g, `"\"name\":"`) || strings.Contains(g, "lore") {
		t.Error("system prompt or grammar is off")
	}
}

func TestFleshOutKeepsWhatTheThinCardSaid(t *testing.T) {
	old := "Mara is a sailor. She is grumpy and has a parrot.\nScar on her chin"
	now := "Who: a veteran sailing hand.\nTells: grumpy, whistles."
	got := LostFacts(old, now, "Mara")
	if len(got) != 2 || got[0] != "She is grumpy and has a parrot." || got[1] != "Scar on her chin" {
		t.Errorf("lost = %q", got)
	}
	in := conceiveIn()
	in.Name = "Mara"
	in.Existing = &ExistingCard{Description: "Mara is a sailor. She has a parrot."}
	c, err := ParseConceive(`{"name":"Mara","description":"Who: a sailor of forty.","personality":"Grumpy."}`, in)
	if err != nil || !strings.HasSuffix(c.Description, "\n\nAlso: She has a parrot.") {
		t.Errorf("description = %q, %v", c.Description, err)
	}
	c, _ = ParseConceive(`{"name":"Mara","description":"Who: a sailor with a green parrot."}`, in)
	if strings.Contains(c.Description, "Also:") {
		t.Errorf("nothing was lost, yet: %q", c.Description)
	}
}
