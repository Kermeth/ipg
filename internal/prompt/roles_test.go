package prompt

import (
	"strings"
	"testing"
)

func TestClassifyMention(t *testing.T) {
	cases := []struct {
		in         Mention
		kind, name string
		role       string
	}{
		{Mention{Kind: "person", Name: "Mara", Role: "Fence"}, MentionPerson, "Mara", "fence"},
		{Mention{Name: "Mara"}, MentionPerson, "Mara", ""},
		{Mention{Kind: "role", Name: "", Role: "the Innkeeper"}, MentionRole, "", "innkeeper"},
		{Mention{Kind: "role", Name: "Innkeeper", Role: "innkeeper"}, MentionRole, "", "innkeeper"},
		{Mention{Kind: "role", Name: "Innkeeper"}, MentionRole, "", "innkeeper"},
		{Mention{Kind: "person", Name: "the innkeeper"}, MentionRole, "", "innkeeper"},
		{Mention{Kind: "person", Name: "Innkeeper", Role: "innkeeper"}, MentionRole, "", "innkeeper"},
		{Mention{Kind: "role", Name: "Bram", Role: "innkeeper"}, MentionPerson, "Bram", "innkeeper"},
		{Mention{Kind: "person", Name: "bandits"}, MentionGroup, "bandits", "bandits"},
		{Mention{Kind: "person", Name: "the guards"}, MentionGroup, "guards", "guards"},
		{Mention{Kind: "group", Name: "Bandits"}, MentionGroup, "Bandits", ""},
		{Mention{Kind: "creature", Name: "Siren"}, MentionCreature, "Siren", ""},
		{Mention{Kind: "person", Name: "the Siren of the Strait"}, MentionPerson, "the Siren of the Strait", ""},
		{Mention{Kind: "Nonsense", Name: "the gate guard"}, MentionRole, "", "gate guard"},
		{Mention{Kind: "person", Name: "la posadera"}, MentionRole, "", "posadera"},
		{Mention{Kind: "role", Role: "captain of the guards"}, MentionRole, "", "captain of the guards"},
	}
	for _, c := range cases {
		got := classifyMention(c.in)
		if got.Kind != c.kind || got.Name != c.name || got.Role != c.role {
			t.Errorf("classifyMention(%+v) = %+v, want %s %q %q", c.in, got, c.kind, c.name, c.role)
		}
	}
}

func TestCommonNoun(t *testing.T) {
	text := "The innkeeper sets two mugs down. \"Bandits on the road,\" he says. The bandits ran. \"Bram's ale is good,\" said Odo to Bram. A Siren sang."
	cases := map[string]bool{
		"Innkeeper": true,  // only "The innkeeper"
		"Bandits":   true,  // "bandits" in lowercase, capitalised only at a sentence start
		"Bram":      false, // capitalised inside a sentence
		"Siren":     false, // never lowercase
		"Mara":      false, // not in the text
		"innkeeper": false, // already lowercase: classifyMention's business
	}
	for name, want := range cases {
		if got := commonNoun(name, text); got != want {
			t.Errorf("commonNoun(%q) = %v, want %v", name, got, want)
		}
	}
}

func TestRoleHead(t *testing.T) {
	cases := map[string]string{
		"innkeeper of the Rusty Anchor": "innkeeper",
		"the Anchor's innkeeper":        "innkeeper",
		"Gate guard":                    "guard",
		"captain of the Grey Heron":     "captain",
		"":                              "",
		"posadera de la Gaviota":        "posadera",
		"posadero · El Ancla Oxidada":   "posadero",
	}
	for in, want := range cases {
		if got := RoleHead(in); got != want {
			t.Errorf("RoleHead(%q) = %q, want %q", in, got, want)
		}
	}
	if !SameRole("the innkeeper", "innkeeper of the Rusty Anchor") || SameRole("innkeeper", "guard") || SameRole("", "") {
		t.Error("SameRole")
	}
}

func TestNewPeopleKinds(t *testing.T) {
	in := []Mention{
		{Kind: "role", Role: "innkeeper", Note: "pours ale"},
		{Kind: "role", Name: "Innkeeper", Role: "the innkeeper", Note: "again"},
		{Kind: "group", Name: "bandits", Note: "ambush"},
		{Kind: "role", Role: "captain", Note: "known here"},
		{Kind: "person", Name: "Odo", Note: "known"},
		{Kind: "person", Name: "Selka", Role: "clerk", Note: "a temple clerk"},
	}
	got := newPeople(in, []string{"Odo", "Bram"}, []KnownRole{{Name: "Bram", Role: "captain of the Heron"}}, "")
	var kinds []string
	for _, m := range got {
		kinds = append(kinds, m.Kind+":"+m.Name+":"+m.Role)
	}
	want := "person:Selka:clerk role::innkeeper group:bandits:"
	if strings.Join(kinds, " ") != want {
		t.Errorf("newPeople = %v, want %s", kinds, want)
	}
}

func TestExtractKnownRoles(t *testing.T) {
	in := ExtractInput{PlayerName: "Aria", Present: []string{"Aria", "Bram"}, KnownPeople: []string{"Aria", "Bram"},
		KnownRoles: []KnownRole{{Name: "Bram", Role: "innkeeper"}}, Window: []Line{{Name: "Bram", Role: "character", Content: "Ale?"}}}
	msgs, grammar := BuildExtract(in)
	if !strings.Contains(msgs[1].Content, "Known people: Aria, Bram (innkeeper)") {
		t.Errorf("known people line missing:\n%s", msgs[1].Content)
	}
	if !strings.Contains(grammar, `pkind ::=`) || !strings.Contains(grammar, `\"role\":`) {
		t.Errorf("grammar lacks the person kinds:\n%s", grammar)
	}
	x, err := ParseExtract(`{"events": [], "new_people": [{"kind": "role", "name": "", "role": "innkeeper", "note": "x"},
		{"kind": "role", "name": "", "role": "stable hand", "note": "y"}], "new_places": []}`, in)
	if err != nil {
		t.Fatal(err)
	}
	if len(x.NewPeople) != 1 || x.NewPeople[0].Role != "stable hand" {
		t.Errorf("new people = %+v", x.NewPeople)
	}
}

func TestAlignRoles(t *testing.T) {
	evs := []ExtractedEvent{
		{Text: "El posadero sirve guiso.", Characters: []string{"Aria", "el posadero"}},
		{Text: "Aria paga al posadero.", Characters: []string{"Aria", "el posadero", "el capitán"}},
	}
	got := alignRoles([]Mention{{Kind: MentionRole, Role: "dueño de el ancla oxidada"}, {Kind: MentionRole, Role: "capitán"}}, evs, nil)
	if got[0].Role != "posadero" || got[1].Role != "capitán" {
		t.Errorf("aligned = %+v", got)
	}
	// Two unknown roles in the events: nothing to go on.
	evs[1].Characters = append(evs[1].Characters, "la cocinera")
	got = alignRoles([]Mention{{Kind: MentionRole, Role: "dueño"}}, evs, nil)
	if got[0].Role != "dueño" {
		t.Errorf("guessed = %+v", got)
	}
}

func TestTextNamesRole(t *testing.T) {
	yes := []string{"The innkeeper informs Aria about bandits.", "Aria paid the innkeeper three copper.",
		"The Anchor's innkeeper shrugged.", "Aria habló con el posadero.", "Aria pagó al posadero tres monedas.", "La sopa del posadero estaba caliente."}
	no := []string{"Aria asked about innkeepers.", "An innkeeper's guild exists.", "Odo poured ale."}
	for _, s := range yes {
		role := "innkeeper at Rusty Anchor"
		if strings.Contains(s, "posadero") {
			role = "posadero"
		}
		if !TextNamesRole(s, role) {
			t.Errorf("TextNamesRole(%q) = false", s)
		}
	}
	for _, s := range no {
		if TextNamesRole(s, "innkeeper") {
			t.Errorf("TextNamesRole(%q) = true", s)
		}
	}
	if !verbPhrase("runs the rusty anchor") || !verbPhrase("works at the docks") || verbPhrase("gate guard") ||
		verbPhrase("captain of the guards") || verbPhrase("boss") {
		t.Error("verbPhrase")
	}
}

func TestLoreKeys(t *testing.T) {
	if LoreKey("the Bandits") != "bandit" || LoreKey("bandido") != "bandido" || LoreKey("Sirens of the Strait") != "sirens of the strait" {
		t.Errorf("LoreKey: %q %q %q", LoreKey("the Bandits"), LoreKey("bandido"), LoreKey("Sirens of the Strait"))
	}
	if got := strings.Join(LoreKeys("the bandidos"), ","); got != "bandidos,bandido" {
		t.Errorf("LoreKeys = %s", got)
	}
	if got := strings.Join(LoreKeys("Siren"), ","); got != "siren,sirens" {
		t.Errorf("LoreKeys = %s", got)
	}
	if !TextMentions("A bandit stopped the cart.", "bandits") || !TextMentions("Los bandidos huyeron.", "bandido") ||
		TextMentions("Aria laughed.", "bandits") {
		t.Error("TextMentions")
	}
}
