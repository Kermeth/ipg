package app

import (
	"strings"
	"testing"

	"ipg/internal/store"
)

// socialCast: Mira and Odo share the market, Bea and Cal the docks,
// Dan is at the tower and Eve's place is unknown.
func socialCast() []store.Character {
	return []store.Character{
		{ID: "mira", Name: "Mira", LocationID: "market"},
		{ID: "odo", Name: "Odo", LocationID: "market"},
		{ID: "bea", Name: "Bea", LocationID: "docks"},
		{ID: "cal", Name: "Cal", LocationID: "docks"},
		{ID: "dan", Name: "Dan", LocationID: "tower"},
		{ID: "eve", Name: "Eve"},
	}
}

func socialEvent(id, text string, chars, wit []string) store.Event {
	return store.Event{ID: id, Kind: "conflict", Importance: 7, Origin: store.OriginChat,
		Text: text, Characters: chars, Witnesses: wit}
}

func pairOf(pair []store.Character, e *store.Event) string {
	if e == nil {
		if pair != nil {
			return "pair without an incident"
		}
		return ""
	}
	if len(pair) != 2 {
		return "malformed pair"
	}
	return e.ID + ":" + pair[0].ID + "," + pair[1].ID
}

func TestSocialIncidentChoosesOneWitnessedPair(t *testing.T) {
	breach := socialEvent("breach", "Odo broke his promise to Mira.", []string{"Odo", "Mira"}, []string{"mira", "odo", "player"})
	got := pairOf(socialIncident(socialCast(), []store.Event{breach}, nil))
	if got != "breach:odo,mira" {
		t.Fatalf("got %q", got)
	}

	for name, mutate := range map[string]func(*store.Event){
		"generated":       func(e *store.Event) { e.Origin = store.OriginMeanwhile },
		"minor":           func(e *store.Event) { e.Importance = 4 },
		"ordinary kind":   func(e *store.Event) { e.Kind = "other" },
		"missing witness": func(e *store.Event) { e.Witnesses = []string{"mira", "player"} },
		"by mention only": func(e *store.Event) { e.Text = "Odo broke his promise." },
		"separate places": func(e *store.Event) {
			e.Characters, e.Text, e.Witnesses = []string{"Odo", "Dan"}, "Odo broke his promise to Dan.", []string{"odo", "dan"}
		},
		"unknown place": func(e *store.Event) {
			e.Characters, e.Text, e.Witnesses = []string{"Odo", "Eve"}, "Odo broke his promise to Eve.", []string{"odo", "eve"}
		},
		"present character": func(e *store.Event) {
			e.Characters, e.Text, e.Witnesses = []string{"Odo", "Aria"}, "Odo broke his promise to Aria.", []string{"odo", "player"}
		},
		"one person twice": func(e *store.Event) { e.Characters, e.Text = []string{"Odo", "odo"}, "Odo argued with himself." },
		"three people": func(e *store.Event) {
			e.Characters, e.Text = []string{"Odo", "Mira", "Bea"}, "Odo, Mira and Bea fought."
		},
	} {
		e := breach
		mutate(&e)
		if got := pairOf(socialIncident(socialCast(), []store.Event{e}, nil)); got != "" {
			t.Errorf("%s: picked %q", name, got)
		}
	}
	if got := pairOf(socialIncident(socialCast()[:1], []store.Event{breach}, nil)); got != "" {
		t.Errorf("a lone NPC picked %q", got)
	}
}

func TestSocialIncidentNewerEventsCloseOlderOnes(t *testing.T) {
	breach := socialEvent("breach", "Odo broke his promise to Mira.", []string{"Odo", "Mira"}, []string{"mira", "odo"})
	docks := socialEvent("docks", "Bea accused Cal of theft.", []string{"Bea", "Cal"}, []string{"bea", "cal"})

	followUp := socialEvent("follow", "Mira locked her tools away from Odo.", []string{"Mira", "Odo"}, []string{"mira", "odo"})
	followUp.Origin, followUp.Kind, followUp.Importance = store.OriginMeanwhile, "relationship", 3

	// The player usually takes part in a scene, so a reconciliation can
	// involve three people. It still settles the older breach.
	reconcile := socialEvent("peace", "Aria helped Mira and Odo make peace.", []string{"Aria", "Mira", "Odo"}, []string{"mira", "odo", "player"})
	reconcile.Kind = "relationship"

	for name, tc := range map[string]struct {
		events []store.Event
		want   string
	}{
		"own follow-up cannot feed itself":   {[]store.Event{breach, followUp}, ""},
		"group reconciliation":               {[]store.Event{breach, reconcile}, ""},
		"other pairs stay independent":       {[]store.Event{docks, breach, followUp}, "docks:bea,cal"},
		"group event leaves other pairs":     {[]store.Event{docks, reconcile}, "docks:bea,cal"},
		"newest qualifying incident":         {[]store.Event{docks, breach}, "breach:odo,mira"},
		"a later breach reopens after peace": {[]store.Event{reconcile, breach}, "breach:odo,mira"},
	} {
		if got := pairOf(socialIncident(socialCast(), tc.events, nil)); got != tc.want {
			t.Errorf("%s: got %q, want %q", name, got, tc.want)
		}
	}
}

// Whoever the incident names first would otherwise act every time.
func TestSocialActorsTakeTurns(t *testing.T) {
	w := newSocialWorld(t)
	var order []string
	for range 4 {
		in := offstagePlan(t, w.chatFixture)
		if !in.Social {
			t.Fatalf("no social turn: %+v", in)
		}
		order = append(order, in.Characters[0].Name)
		w.travel(t, "Tavern")
		w.travel(t, "Docks")
	}
	if got := strings.Join(order, " "); got != "Odo Odo Mira Mira" {
		t.Errorf("actors = %s", got)
	}
}
