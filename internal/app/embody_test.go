package app

import (
	"testing"

	"ipg/internal/rules"
	"ipg/internal/store"
)

// A threat is allowed to be named with a description and a character is not, so the two
// validators run in that order and neither alone is right.
func TestAdversaryNameTakesBothValidators(t *testing.T) {
	for _, tc := range []struct{ raw, want string }{
		// ProposedName's work: the article goes, and the two spellings become one character.
		{"the Serpent Lord", "Serpent Lord"},
		{"Serpent Lord", "Serpent Lord"},
		// Not lowercased, and that is ProposedName's own documented rule rather than an
		// accident here: a word with an inner capital is left alone so "McRae" survives.
		{"SERPENT LORD", "SERPENT LORD"},
		// A threat named as a short phrase still goes through ProposedName, which title-cases
		// it. Worth pinning as the behaviour it is: a deadline given a body is a character
		// called Guild's Deadline, which reads oddly and is still the honest thing to do —
		// the app has exactly one concept for "something with tags the dice can reach".
		{"the guild's deadline", "Guild's Deadline"},
		// Too long for a person's name, so ProposedItemName catches it with the author's own
		// casing kept — the distinction between "a rising flood" and "the Rising Flood".
		{"the thing in the flooded levels", "the thing in the flooded levels"},
		// Neither will take these.
		{"", ""},
		{"   ", ""},
	} {
		if got := adversaryName(tc.raw); got != tc.want {
			t.Errorf("adversaryName(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
}

// The write, end to end: a character that is NOT ephemeral, its traits as permanent tags, and
// the threat pointing at it.
//
// Not ephemeral is the load-bearing half. A walk-on is deleted at the next close by
// ForgetWalkOns unless the chronicler left a trace of it, and a monster the campaign spent a
// generation building must not evaporate because the scene it arrived in was quiet.
func TestWriteBodyMakesAPermanentCharacterTheDiceCanReach(t *testing.T) {
	_, st, ctx := newSessionService(t)
	c, _, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "C", CharacterName: "Kyros"})
	if err != nil {
		t.Fatal(err)
	}
	th, err := st.CreateThreat(ctx, c.ID, store.NewThreat{
		Name: "the Serpent Lord", Detail: "It takes the delta villages one by one.",
		Segments: store.DefaultSegments,
	})
	if err != nil {
		t.Fatal(err)
	}

	ch, err := writeBody(ctx, st, c.ID, c, th, Embodiment{
		CampaignID: c.ID, ThreatID: th.ID, Name: "the Serpent Lord",
		Persona: "A coiled thing the length of a barge.",
		Traits: []TraitProposal{
			{Slug: "thick-hided", Polarity: 1},
			{Slug: "huge", Polarity: 1},
			{Slug: "cold-blooded", Polarity: -1},
		},
		Weakness: "cold-blooded",
		How:      "Draw it above the waterline in a frost.",
	})
	if err != nil {
		t.Fatalf("writeBody: %v", err)
	}
	if ch.Name != "Serpent Lord" {
		t.Errorf("name = %q", ch.Name)
	}
	if ch.Ephemeral {
		t.Error("the body is a walk-on, so ForgetWalkOns will delete it at the next close")
	}
	if ch.Persona == "" {
		t.Error("no persona: the thing is a name again")
	}

	tags, err := st.EffectiveTags(ctx, c.ID, ch.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(tags) != 3 {
		t.Fatalf("got %d tags, want 3: %+v", len(tags), tags)
	}
	var positive, negative int
	for _, tag := range tags {
		if tag.Scope != rules.ScopePermanent {
			t.Errorf("%s has scope %q — a trait is permanent", tag.Slug, tag.Scope)
		}
		if tag.Polarity > 0 {
			positive++
		} else {
			negative++
		}
	}
	// Both signs, which IS the feature: a target's tags invert, so the positives make it hard
	// and the negative is the way in.
	if positive != 2 || negative != 1 {
		t.Errorf("got %d strengths and %d ways in", positive, negative)
	}

	// The link, which is the column that was never filled before this existed.
	got, err := st.Threat(ctx, c.ID, th.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.EntityID != ch.ID {
		t.Errorf("threat entity = %q, want the body it was just given", got.EntityID)
	}

	// What the threat says it will do is what the thing wants, so it is eligible for the world
	// tick — a monster that never schemes off-screen is scenery.
	state, err := st.NPCState(ctx, ch.ID)
	if err != nil {
		t.Fatal(err)
	}
	if state.LongTermGoal != th.Detail {
		t.Errorf("long-term goal = %q, want the threat's own line", state.LongTermGoal)
	}
	if state.Disposition != adversaryDisposition {
		t.Errorf("disposition = %d, want %d", state.Disposition, adversaryDisposition)
	}
	// The number is definitional; the reason is prose, and Go writes no prose.
	if state.DispositionReason != "" {
		t.Errorf("Go invented a disposition reason: %q", state.DispositionReason)
	}
}

// The re-validation on the accept path. A trait is a permanent ±1 on every roll aimed at this
// thing for the rest of the campaign, and the review panel lets the player edit the list.
func TestWriteBodyRefusesConditionsFromThePanel(t *testing.T) {
	_, st, ctx := newSessionService(t)
	c, _, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "C", CharacterName: "Kyros"})
	if err != nil {
		t.Fatal(err)
	}
	th, err := st.CreateThreat(ctx, c.ID, store.NewThreat{Name: "the Serpent Lord", Segments: 6})
	if err != nil {
		t.Fatal(err)
	}

	ch, err := writeBody(ctx, st, c.ID, c, th, Embodiment{
		CampaignID: c.ID, ThreatID: th.ID, Name: "the Serpent Lord", Persona: "A coiled thing.",
		Traits: []TraitProposal{
			{Slug: "wounded", Polarity: -1},     // a condition: a permanent one could never heal
			{Slug: "armoured", Polarity: 1},     // a condition: mail comes off
			{Slug: "venomous", Polarity: 1},     // a trait
			{Slug: "light-blind", Polarity: -1}, // a trait
		},
	})
	if err != nil {
		t.Fatalf("writeBody: %v", err)
	}
	tags, err := st.EffectiveTags(ctx, c.ID, ch.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(tags) != 2 {
		t.Fatalf("got %d tags, want the two that are traits: %+v", len(tags), tags)
	}
	for _, tag := range tags {
		if tag.Slug == "wounded" || tag.Slug == "armoured" {
			t.Errorf("%q was written as a permanent trait", tag.Slug)
		}
	}
}

// What the opening beat is handed, and — more importantly — what it is not.
func TestArrivalOfSplitsStrengthsFromTheWayIn(t *testing.T) {
	s, st, ctx := newSessionService(t)
	c, _, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "C", CharacterName: "Kyros"})
	if err != nil {
		t.Fatal(err)
	}
	th, err := st.CreateThreat(ctx, c.ID, store.NewThreat{
		Name: "the Serpent Lord", Detail: "It takes the villages.", Segments: 6,
	})
	if err != nil {
		t.Fatal(err)
	}

	// A threat with no body reads exactly as it did before any of this existed.
	bare := s.arrivalOf(ctx, c.ID, th)
	if bare.HasBody() {
		t.Error("a bodiless threat reported a body")
	}
	if bare.Name != th.Name || bare.Detail != th.Detail {
		t.Errorf("bare arrival = %+v", bare)
	}

	ch, err := writeBody(ctx, st, c.ID, c, th, Embodiment{
		CampaignID: c.ID, ThreatID: th.ID, Name: th.Name, Persona: "A coiled thing.",
		Traits: []TraitProposal{
			{Slug: "huge", Polarity: 1},
			{Slug: "thick-hided", Polarity: 1},
			{Slug: "cold-blooded", Polarity: -1},
		},
		Weakness: "cold-blooded",
	})
	if err != nil {
		t.Fatal(err)
	}
	th, _ = st.Threat(ctx, c.ID, th.ID)

	arrival := s.arrivalOf(ctx, c.ID, th)
	if !arrival.HasBody() {
		t.Fatal("the body did not reach the arrival")
	}
	if arrival.Name != ch.Name {
		t.Errorf("arrival name = %q, want the cast's %q", arrival.Name, ch.Name)
	}
	if len(arrival.Strengths) != 2 {
		t.Errorf("strengths = %+v, want the two positives", arrival.Strengths)
	}
	if len(arrival.Weakness) != 1 || arrival.Weakness[0].Slug != "cold-blooded" {
		t.Errorf("weakness = %+v", arrival.Weakness)
	}

	// A CONDITION picked up in play does not travel with the body. The opening already carries
	// everyone's live tags through Presence, and what belongs here is what the thing IS.
	if _, err := st.AddTag(ctx, c.ID, rules.Tag{
		OwnerID: ch.ID, Slug: "wounded", Label: "wounded",
		Polarity: -1, Scope: rules.ScopeUntilHealed,
	}); err != nil {
		t.Fatal(err)
	}
	again := s.arrivalOf(ctx, c.ID, th)
	if len(again.Strengths)+len(again.Weakness) != 3 {
		t.Errorf("a condition reached the arrival: %+v / %+v", again.Strengths, again.Weakness)
	}
}
