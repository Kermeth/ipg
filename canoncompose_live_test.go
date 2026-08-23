package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"ipg/internal/rules"
	"ipg/internal/store"
)

// The whole world-building path against a live model, both passes in one queue slot.
//
//	IPG_KOBOLD_URL=http://localhost:5001 go test . -run LiveComposeWorld -v
//
// The agent's live test covers whether the canon is any good. This covers what only the
// service can be wrong about: that the two passes share one slot, that a rule and its rider
// survive being accepted, and — the one that matters — that accepting the prose WITHOUT the
// mechanics leaves a rule that changes no dice at all. That is the default the review panel
// offers, so it is the path most authors will actually take.
func TestLiveComposeWorldThenAccept(t *testing.T) {
	url := os.Getenv("IPG_KOBOLD_URL")
	if url == "" {
		t.Skip("IPG_KOBOLD_URL not set")
	}
	ctx := context.Background()

	st, err := store.Open(filepath.Join(t.TempDir(), "ipg.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.SetSetting(ctx, "kobold.endpoint", url); err != nil {
		t.Fatal(err)
	}
	settings := NewSettingsService(st)
	if err := settings.ServiceStartup(ctx, application.ServiceOptions{}); err != nil {
		t.Fatal(err)
	}
	canon := NewCanonService(st, settings, newModelQueues())

	c, _, err := st.CreateCampaign(ctx, store.NewCampaign{
		Name: "The Hollow Crown", CharacterName: "Trancos",
		Brief: "A kingdom rots from its capital outward.",
	})
	if err != nil {
		t.Fatal(err)
	}

	const notes = "The king has been dead nine years and nobody has said so out loud. The " +
		"regency governs from Ardsmoor.\n\n" +
		"Magic works, but it is chaotic — every spell risks taking something back from the " +
		"caster. Hedge-witches are tolerated; anyone who studied at a college is not.\n\n" +
		"The dead stay dead. There is no resurrection in this world.\n\n" +
		"The Ashen Circle are money-lenders out of the harbour district. They own the paper " +
		"on half the city's guilds and believe a debt is a form of ownership. They never " +
		"forgive one, and they always collect in person."

	start := time.Now()
	got, err := canon.ComposeWorld(ctx, ComposeWorldInput{CampaignID: c.ID, Notes: notes})
	if err != nil {
		t.Fatalf("ComposeWorld: %v", err)
	}
	if got.ErrorCode != "" {
		t.Fatalf("errorCode = %q", got.ErrorCode)
	}
	t.Logf("composed in %v — %d rules, %d factions",
		time.Since(start).Round(time.Millisecond), len(got.Rules), len(got.Factions))
	for _, r := range got.Rules {
		t.Logf("   [%-10s w%d] %s", r.Kind, r.Weight, r.Text)
		if r.Rider != nil {
			t.Logf("        mechanics: %s (global=%v)", r.Summary, r.Global)
		}
		if r.RiderDropped {
			t.Logf("        mechanics dropped")
		}
	}
	for _, f := range got.Factions {
		t.Logf("   %s — %s", f.Name, f.Summary)
	}
	for _, why := range got.Dropped {
		t.Logf("   dropped: %s", why)
	}

	if len(got.Rules) == 0 {
		t.Fatal("a page of world notes produced no rules")
	}
	if got.FactionsErrorCode == "" && len(got.Factions) == 0 {
		t.Error("the notes name an organisation and no faction came back")
	}
	// Every rider must carry a summary a person can read, or the review is a checkbox next to
	// a JSON blob.
	for _, r := range got.Rules {
		if r.Rider != nil && strings.TrimSpace(r.Summary) == "" {
			t.Errorf("%q has mechanics and no summary", r.Text)
		}
	}

	// Nothing has been written yet. ComposeWorld proposes, exactly as Infer and Compose do.
	before, err := canon.View(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(before.Rules) != 0 || len(before.Factions) != 0 {
		t.Fatalf("ComposeWorld wrote canon: %d rules, %d factions",
			len(before.Rules), len(before.Factions))
	}

	// Accept the prose and NOT the mechanics — the panel's default, and the path most authors
	// will take. Every rule must land, and not one die may move because of it.
	prose := make([]RuleProposal, 0, len(got.Rules))
	for _, r := range got.Rules {
		r.Rider = nil
		prose = append(prose, r)
	}
	view, err := canon.AcceptCanon(ctx, AcceptCanonInput{
		CampaignID: c.ID, Rules: prose, Factions: got.Factions,
	})
	if err != nil {
		t.Fatalf("AcceptCanon: %v", err)
	}
	if len(view.Rules) != len(prose) {
		t.Errorf("accepted %d rules, %d landed", len(prose), len(view.Rules))
	}
	for _, r := range view.Rules {
		if r.Rider != nil {
			t.Errorf("%q was stored with mechanics nobody ticked", r.Text)
		}
	}

	// The canon block is what actually reaches a prompt, and it has a budget. A world bible
	// that overflows it on the first pass is one the model never fully sees.
	t.Logf("canon block: %d/%d tokens, %d omitted",
		view.Preview.Tokens, view.Preview.Budget, view.Preview.Omitted)
	if view.Preview.Omitted > 0 {
		t.Logf("NOTE: %d entries do not fit the budget", view.Preview.Omitted)
	}
}

// A rider that IS ticked has to survive the round trip and then actually fire, or the whole
// feature is a checkbox that does nothing.
func TestLiveComposeWorldRiderReachesTheDice(t *testing.T) {
	url := os.Getenv("IPG_KOBOLD_URL")
	if url == "" {
		t.Skip("IPG_KOBOLD_URL not set")
	}
	ctx := context.Background()

	st, err := store.Open(filepath.Join(t.TempDir(), "ipg.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.SetSetting(ctx, "kobold.endpoint", url); err != nil {
		t.Fatal(err)
	}
	settings := NewSettingsService(st)
	if err := settings.ServiceStartup(ctx, application.ServiceOptions{}); err != nil {
		t.Fatal(err)
	}
	canon := NewCanonService(st, settings, newModelQueues())

	c, _, err := st.CreateCampaign(ctx, store.NewCampaign{Name: "C", CharacterName: "Trancos"})
	if err != nil {
		t.Fatal(err)
	}

	got, err := canon.ComposeWorld(ctx, ComposeWorldInput{
		CampaignID: c.ID,
		Notes: "Magic is chaotic. Every spell risks taking something back from the caster, and " +
			"a failed one leaves the caster drained.",
	})
	if err != nil {
		t.Fatalf("ComposeWorld: %v", err)
	}
	if got.ErrorCode != "" {
		t.Fatalf("errorCode = %q", got.ErrorCode)
	}

	var withRider *RuleProposal
	for i := range got.Rules {
		t.Logf("[%s w%d] %s", got.Rules[i].Kind, got.Rules[i].Weight, got.Rules[i].Text)
		if got.Rules[i].Rider != nil {
			t.Logf("   mechanics: %s", got.Rules[i].Summary)
			if withRider == nil {
				withRider = &got.Rules[i]
			}
		}
	}
	if withRider == nil {
		t.Skip("this run proposed no mechanics; the rule text path is covered elsewhere")
	}

	view, err := canon.AcceptCanon(ctx, AcceptCanonInput{
		CampaignID: c.ID, Rules: []RuleProposal{*withRider},
	})
	if err != nil {
		t.Fatalf("AcceptCanon: %v", err)
	}
	if len(view.Rules) != 1 || view.Rules[0].Rider == nil {
		t.Fatalf("the rider did not survive being accepted: %+v", view.Rules)
	}

	// Now roll with it, through the real engine. A rider that stores fine and never fires is
	// the exact bug the enumerated action-kind vocabulary exists to prevent.
	stored := view.Rules[0].Rider
	kind := "cast"
	if len(stored.When.ActionKind) > 0 {
		kind = stored.When.ActionKind[0]
	}
	res := rules.Resolve(rules.Request{
		Seed: 1, Turn: 1, Kind: kind,
		Rules: []rules.WorldRule{{ID: view.Rules[0].ID, Active: true, Rider: stored}},
	})
	t.Logf("resolve on a %q roll: fired=%v modifiers=%+v", kind, res.FiredRules, res.Modifiers)
	if len(res.FiredRules) == 0 {
		t.Errorf("the accepted rider never fired on a %q roll — its own action kind", kind)
	}
}
