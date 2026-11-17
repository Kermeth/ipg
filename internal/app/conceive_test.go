package app

import (
	"strings"
	"testing"

	"ipg/internal/apperr"
	"ipg/internal/inspire"
	"ipg/internal/prompt"
	"ipg/internal/store"
)

const conceivedAnswer = `{"name":"Bastian Thorne","description":"Who: a retired knight who bakes.\nLook: floury hands.",` +
	`"personality":"Quiet.","core":"the baker; stoic","strengths":["endurance"],"weaknesses":["bad knees"],` +
	`"examples":["*Kneads.* \"Bread waits.\""],"outfit":"a floury apron","inventory":["a bread peel","3 silver"],` +
	`"backstory":[{"text":"He lost his estate to debt.","importance":8}],` +
	`"bonds":[{"with":"Odo","bond":"his drinking friend","closeness":3},{"with":"{{user}}","bond":"saved his bakery","closeness":4}]}`

func TestConceiveStoresNothing(t *testing.T) {
	f := newChatFixture(t)
	f.npc(t, "Odo", "")
	if _, err := f.chat.View(f.ctx, f.world.ID); err != nil {
		t.Fatal(err)
	}
	before, _ := f.st.Characters(f.ctx, f.world.ID)
	f.model.picks = []string{conceivedAnswer}
	c, err := f.chat.Conceive(f.ctx, f.world.ID, ConceiveRequest{Idea: "a baker", Traits: map[string]int{"want": 1, "nope": 2}, BondTo: "odo"})
	if err != nil {
		t.Fatal(err)
	}
	if c.Fields.Name != "Bastian Thorne" || c.Outfit != "a floury apron" || len(c.Backstory) != 1 || len(c.Fields.Bonds) != 2 {
		t.Fatalf("conceived = %+v", c)
	}
	if !strings.Contains(c.Fields.MesExample, `"Bread waits."`) {
		t.Errorf("examples = %q", c.Fields.MesExample)
	}
	user := f.model.lastRequest()["messages"].([]any)[1].(map[string]any)["content"].(string)
	for _, want := range []string{"The idea: a baker", "wants: to pay off a debt", "tie with Odo"} {
		if !strings.Contains(user, want) {
			t.Errorf("request lacks %q:\n%s", want, user)
		}
	}
	after, _ := f.st.Characters(f.ctx, f.world.ID)
	if len(after) != len(before) {
		t.Error("Conceive stored a character")
	}
	if _, err := f.chat.Conceive(f.ctx, f.world.ID, ConceiveRequest{}); apperr.CodeOf(err) != apperr.CodeInvalidInput {
		t.Errorf("an empty request: %v", err)
	}
}

func TestAdoptCharacterSeedsAndPlaces(t *testing.T) {
	f := newChatFixture(t)
	if _, err := f.chat.View(f.ctx, f.world.ID); err != nil {
		t.Fatal(err)
	}
	here, _ := f.st.CreateLocation(f.ctx, f.world.ID, "Bakery", "", 0, 0)
	there, _ := f.st.CreateLocation(f.ctx, f.world.ID, "Docks", "", 100, 0)
	if _, err := f.chat.Travel(f.ctx, f.world.ID, here.ID, nil); err != nil {
		t.Fatal(err)
	}
	f.model.picks = []string{conceivedAnswer}
	c, err := f.chat.Conceive(f.ctx, f.world.ID, ConceiveRequest{Idea: "a baker", PlaceID: there.ID})
	if err != nil {
		t.Fatal(err)
	}
	f.model.looks = []string{`{"count": "1boy", "tags": ["old man", "grey beard"]}`}
	ad, err := f.chat.AdoptCharacter(f.ctx, f.world.ID, c, false)
	if err != nil {
		t.Fatal(err)
	}
	ch := ad.Character
	if ch.Name != "Bastian Thorne" || ch.LocationID != there.ID || ad.Present || ch.Appearance == "" {
		t.Errorf("adopted = %+v, present %v", ch, ad.Present)
	}
	states, _ := f.st.States(f.ctx, f.world.ID)
	st := states[ch.ID]
	if st.Outfit != "a floury apron" || len(st.Inventory) != 2 || st.Closeness == 0 {
		t.Errorf("state = %+v", st)
	}
	evs, _ := f.st.Events(f.ctx, f.world.ID)
	if len(evs) != 1 || evs[0].Origin != store.OriginCard || len(evs[0].Witnesses) != 1 || evs[0].Witnesses[0] != ch.ID {
		t.Errorf("events = %+v", evs)
	}

	// Where the scene is: offstage unless brought in.
	c.Fields.Name, c.PlaceID = "Wren", here.ID
	ad, err = f.chat.AdoptCharacter(f.ctx, f.world.ID, c, false)
	if err != nil || ad.Present || ad.Character.LocationID != "" {
		t.Errorf("not brought in: %+v, %v", ad, err)
	}
	c.Fields.Name = "Mara"
	ad, err = f.chat.AdoptCharacter(f.ctx, f.world.ID, c, true)
	if err != nil || !ad.Present || ad.Character.LocationID != here.ID {
		t.Errorf("brought in: %+v, %v", ad, err)
	}
	c.Fields.Name = " "
	if _, err := f.chat.AdoptCharacter(f.ctx, f.world.ID, c, false); apperr.CodeOf(err) != apperr.CodeInvalidInput {
		t.Errorf("a nameless character: %v", err)
	}
}

func TestRollTraitsFollowTheWorldsSetting(t *testing.T) {
	f := newChatFixture(t)
	w, _ := f.st.CreateWorld(f.ctx, "Neon", "A rain-soaked city of corporations, cops and smartphones.")
	v, err := f.chars.InspireSetting(f.ctx, w.ID)
	if err != nil || v.Setting != inspire.Modern || !v.Guessed {
		t.Fatalf("guessed = %+v, %v", v, err)
	}
	if v, _ := f.chars.InspireSetting(f.ctx, f.world.ID); v.Setting != "" || !v.Guessed {
		t.Errorf("a drowned port guessed %+v", v)
	}
	for range 50 {
		got, err := f.chars.RollTraits(f.ctx, w.ID, map[string]int{"secret": 2})
		if err != nil || len(got) != 6 || got[4].Row != 2 {
			t.Fatalf("traits = %+v, %v", got, err)
		}
		if row := inspire.Tables[0].Rows[got[0].Row]; !row.Fits(inspire.Modern) {
			t.Fatalf("a modern world rolled %q", row.Text)
		}
	}
	if err := f.chars.SetInspireSetting(f.ctx, w.ID, ""); err != nil {
		t.Fatal(err)
	}
	if v, _ := f.chars.InspireSetting(f.ctx, w.ID); v.Setting != "" || v.Guessed {
		t.Errorf("chosen = %+v", v)
	}
	if err := f.chars.SetInspireSetting(f.ctx, w.ID, "steampunk"); apperr.CodeOf(err) != apperr.CodeInvalidInput {
		t.Errorf("an unknown setting: %v", err)
	}
}

func TestIdeasListWhatTheWorldImplies(t *testing.T) {
	f := newChatFixture(t)
	odo := f.npc(t, "Odo Brask", "")
	eel, _ := f.st.CreateLocation(f.ctx, f.world.ID, "The Gilded Eel", "A tavern.\nOn the canal.", 0, 0)
	f.st.CreateLocation(f.ctx, f.world.ID, "Old Lighthouse", "", 100, 0)
	f.st.SetCharacterLocation(f.ctx, odo.ID, eel.ID)
	f.st.AddThread(f.ctx, store.Thread{WorldID: f.world.ID, Text: "Odo owes the Guild", Status: store.ThreadOpen})
	f.st.AddThread(f.ctx, store.Thread{WorldID: f.world.ID, Text: "Someone lights the lighthouse", Status: store.ThreadOpen})
	mention := func(name, note, msg string, create bool) error {
		_, err := f.st.MentionPerson(f.ctx, store.PersonMention{WorldID: f.world.ID, Name: name, Note: note, MessageID: msg, Create: create})
		return err
	}
	for i := range 3 {
		if err := mention("Bram", "a fisher", "m"+string(rune('0'+i)), true); err != nil {
			t.Fatal(err)
		}
	}
	mention("Sal", "", "m9", true)
	// Counted only once suggested.
	if err := mention("Nobody", "", "m9", false); err == nil {
		t.Error("a mention made a suggestion without create")
	}
	// A role seen in one scene only is not an idea yet.
	if _, err := f.st.MentionPerson(f.ctx, store.PersonMention{WorldID: f.world.ID, Role: "boatman", LocationID: eel.ID,
		SceneID: f.sceneID(t), MessageID: "m9", Create: true}); err != nil {
		t.Fatal(err)
	}
	ideas, err := f.chars.Ideas(f.ctx, f.world.ID)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, i := range ideas {
		got = append(got, i.Kind+":"+i.Name)
	}
	want := "person:Bram person:Sal place:Old Lighthouse thread:Someone lights the lighthouse"
	if strings.Join(got, " ") != want {
		t.Errorf("ideas = %v", got)
	}
	if ideas[0].Mentions != 3 || ideas[0].MessageID != "m2" {
		t.Errorf("Bram = %+v", ideas[0])
	}
}

func TestRecurringPersonIsOfferedOnce(t *testing.T) {
	f := newChatFixture(t)
	odo := f.npc(t, "Odo Brask", "")
	cast := []store.Character{odo}
	win := func(people []string, chars ...string) prompt.Extraction {
		var x prompt.Extraction
		for _, p := range people {
			x.NewPeople = append(x.NewPeople, prompt.Mention{Name: p, Note: "a fisher"})
		}
		x.Events = []prompt.ExtractedEvent{{Text: "talk", Characters: chars}}
		return x
	}
	s1, s2 := f.sceneID(t), f.newScene(t, "")
	at := func(scene, msg string) windowAt { return windowAt{SceneID: scene, MsgID: msg} }
	// Three windows of one long scene are not somebody who keeps coming back.
	f.chat.notePeople(f.ctx, f.world.ID, win([]string{"Bram", "Odo"}, "Bram", "bram", "Odo"), cast, at(s1, "m1"))
	f.chat.notePeople(f.ctx, f.world.ID, win(nil, "Bram", "Nobody"), cast, at(s1, "m2"))
	f.chat.notePeople(f.ctx, f.world.ID, win(nil, "Bram"), cast, at(s1, "m3"))
	if len(offersOf(f)) != 0 {
		t.Fatalf("offered within one scene: %+v", offersOf(f))
	}
	f.chat.notePeople(f.ctx, f.world.ID, win(nil, "Bram"), cast, at(s2, "m4"))
	f.chat.notePeople(f.ctx, f.world.ID, win(nil, "Bram"), cast, at(s2, "m5"))
	offers := offersOf(f)
	if len(offers) != 1 || offers[0].Name != "Bram" || offers[0].Scenes != PromoteScenes || offers[0].MessageID != "m4" {
		t.Errorf("offers = %+v", offers)
	}
	sugg, _ := f.st.Suggestions(f.ctx, f.world.ID)
	if len(sugg) != 1 || sugg[0].Mentions != 5 {
		t.Errorf("suggestions = %+v", sugg)
	}
}

func TestFleshOutKeepsTheCardAndCanBeRestored(t *testing.T) {
	f := newChatFixture(t)
	if _, err := f.chat.View(f.ctx, f.world.ID); err != nil {
		t.Fatal(err)
	}
	mara, _ := f.chars.Create(f.ctx, f.world.ID, store.CharacterFields{Name: "Mara", Description: "A sailor. Grumpy.",
		Bonds: []store.Bond{{With: "Odo", Bond: "her uncle", Closeness: 2}}})
	f.model.picks = []string{`{"name":"Someone Else","description":"Who: Mara, a grumpy sailor of forty.\nLook: tarred hands.",` +
		`"personality":"Grumpy, loyal.","core":"a sailor; grumpy, loyal","strengths":["knots"],"weaknesses":["temper"],` +
		`"examples":["*Spits.* \"Wind's wrong.\""],"outfit":"a tarred coat","inventory":["a knife"],` +
		`"backstory":[{"text":"She lost a ship.","importance":7}],` +
		`"bonds":[{"with":"Odo","bond":"uncle again","closeness":1},{"with":"Jory","bond":"her old captain","closeness":3}]}`}
	c, err := f.chat.FleshOut(f.ctx, f.world.ID, mara.ID, "make her funnier")
	if err != nil {
		t.Fatal(err)
	}
	user := f.model.lastRequest()["messages"].([]any)[1].(map[string]any)["content"].(string)
	if !strings.Contains(user, "Description: A sailor. Grumpy.") || !strings.Contains(user, "further this way: make her funnier") ||
		!strings.Contains(user, "Odo: her uncle") || strings.Contains(user, "- Mara") {
		t.Errorf("request:\n%s", user)
	}
	if c.Fields.Name != "Mara" || len(c.Fields.Bonds) != 2 || c.Fields.Bonds[0].Bond != "her uncle" || c.Fields.Bonds[1].With != "Jory" {
		t.Fatalf("proposed = %+v", c.Fields)
	}
	if got, _ := f.chars.Get(f.ctx, mara.ID); got.Description != "A sailor. Grumpy." {
		t.Error("FleshOut stored the card")
	}
	got, err := f.chat.ApplyFleshOut(f.ctx, f.world.ID, mara.ID, c)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(got.Description, "Who: Mara") || !got.HasOriginal || got.Core != "a sailor; grumpy, loyal" {
		t.Errorf("applied = %+v", got)
	}
	evs, _ := f.st.Events(f.ctx, f.world.ID)
	if len(evs) != 1 {
		t.Errorf("events = %+v", evs)
	}
	back, err := f.chars.RestoreCard(f.ctx, mara.ID)
	if err != nil || back.Description != "A sailor. Grumpy." || len(back.Bonds) != 1 {
		t.Errorf("restored = %+v, %v", back, err)
	}
	if evs, _ := f.st.Events(f.ctx, f.world.ID); len(evs) != 0 {
		t.Errorf("past kept after restore: %+v", evs)
	}
}

func TestFleshOutThePlayer(t *testing.T) {
	f := newChatFixture(t)
	v, err := f.chat.View(f.ctx, f.world.ID)
	if err != nil {
		t.Fatal(err)
	}
	f.chars.Update(f.ctx, v.PlayerID, store.CharacterFields{Name: "Aria", Description: "A merchant heiress with a limp."})
	f.model.picks = []string{`{"name":"Aria","description":"Who: Aria, heiress of a salt fortune.","personality":"Proud and quick.",` +
		`"core":"the heiress","strengths":["haggling"],"weaknesses":["bad leg"],"examples":["\"Mine.\""],"outfit":"silk","inventory":[],` +
		`"backstory":[{"text":"She broke her leg falling from a mast.","importance":6}],` +
		`"bonds":[{"with":"{{user}}","bond":"herself","closeness":5},{"with":"Tomas","bond":"her late father","closeness":4}]}`}
	c, err := f.chat.FleshOut(f.ctx, f.world.ID, v.PlayerID, "")
	if err != nil {
		t.Fatal(err)
	}
	sys := f.model.lastRequest()["messages"].([]any)[0].(map[string]any)["content"].(string)
	if !strings.Contains(sys, "the user's own character, whom the user plays") {
		t.Errorf("system prompt does not say this is the player:\n%s", sys)
	}
	d := c.Fields
	if d.Name != "Aria" || d.Core != "" || d.MesExample != "" || d.Personality != "" ||
		!strings.Contains(d.Description, "Personality: Proud and quick.") || !strings.Contains(d.Description, "Also: A merchant heiress with a limp.") {
		t.Errorf("fields = %+v", d)
	}
	if len(d.Bonds) != 1 || d.Bonds[0].With != "Tomas" {
		t.Errorf("bonds = %+v", d.Bonds)
	}
	got, err := f.chat.ApplyFleshOut(f.ctx, f.world.ID, v.PlayerID, c)
	if err != nil || !got.IsPlayer || !got.HasOriginal || !strings.HasPrefix(got.Description, "Who: Aria") {
		t.Errorf("applied = %+v, %v", got, err)
	}
}
