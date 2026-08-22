package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"

	"ipg/internal/store"
)

// The reported defect, end to end. Skipped unless IPG_KOBOLD_URL is set:
//
//	IPG_KOBOLD_URL=http://localhost:5001 go test . -run LiveAftermath -v
//
// A player asked why they were carrying `wounded`. The answer was an ambush three turns back
// that missed by one, and the beat describing it had a blade glancing off a gambeson and a
// guard stumbling clear — accurate about the miss, silent about the price. The Narrator gets
// rules.Readout, which is dice, modifiers, total and band; the consequences the referee
// pre-committed and Go applied reached it by no route at all.
//
// Two things are asserted and one is reported. Asserted: a check that changed something writes
// that change onto the turn, and it names the person rather than their store id. Reported: the
// prose, because whether a wound was actually SHOWN is a judgement no assertion can make
// without pinning a wording. Read the log.
func TestLiveAftermathReachesTheTurnAndTheProse(t *testing.T) {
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
	session := NewSessionService(st, settings, newModelQueues())

	c, pc, err := st.CreateCampaign(ctx, store.NewCampaign{
		Name: "The Hollow Crown", CharacterName: "Trancos",
		Brief: "A kingdom rots from its capital outward.",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateNPC(ctx, c.ID, "Guard", "A crown soldier on a long watch.", "Clipped."); err != nil {
		t.Fatal(err)
	}

	// Two attempts. The consequences that get applied depend on the band, and a full success
	// can legitimately change nothing about the actor — so one turn is not evidence either way.
	inputs := []string{
		"I try to ambush the guard from behind with my sword.",
		"I press the attack while he is still off balance.",
	}
	for _, input := range inputs {
		if _, err := session.Submit(ctx, c.ID, input, ""); err != nil {
			t.Fatalf("%q: %v", input, err)
		}
	}

	turns, err := st.RecentTurns(ctx, c.ID, 12)
	if err != nil {
		t.Fatal(err)
	}

	checks, recorded := 0, 0
	for _, turn := range turns {
		if turn.Role == store.RolePlayer || turn.Outcome == "" {
			continue
		}
		checks++
		t.Logf("\n  roll:    %s\n  changed: %s\n  prose:   %s",
			turn.Outcome, orNone(turn.Effects), turn.Content)
		if turn.Effects == "" {
			continue
		}
		recorded++
		// A store id in a line the Narrator reads is the failure this rendering exists to
		// avoid: a beat told to describe a change to chr_9f2c… will name somebody.
		if strings.Contains(turn.Effects, "chr_") {
			t.Errorf("a store id reached the prompt:\n%s", turn.Effects)
		}
		if !strings.Contains(turn.Effects, pc.Name) && !strings.Contains(turn.Effects, "Guard") {
			t.Errorf("the change names nobody in the cast:\n%s", turn.Effects)
		}
	}

	if checks == 0 {
		t.Fatal("neither attack rolled any dice at all")
	}
	// Not every band changes something, but two attacks that changed nothing whatsoever means
	// the effects are not being carried rather than that the dice were kind.
	if recorded == 0 {
		t.Errorf("%d checks resolved and not one recorded what it changed", checks)
	}

	// The tags actually written, so the log shows the state the prose above was meant to match.
	tags, err := st.ActiveTags(ctx, c.ID, pc.ID)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("Trancos ends carrying %v", tags)
}

func orNone(s string) string {
	if strings.TrimSpace(s) == "" {
		return "(nothing)"
	}
	return "\n" + s
}
