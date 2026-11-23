package app

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"ipg/internal/dice"
	"ipg/internal/prompt"
	"ipg/internal/store"
)

// TestLiveDice checks that a real model asks for rolls in the built-in preset's format: once
// for the player (the turn waits) and once for an NPC (resolved in the same turn). Whether a
// model writes the marker is its choice, so a miss is logged, not failed.
func TestLiveDice(t *testing.T) {
	url := os.Getenv("IPG_LLM_URL")
	if url == "" {
		t.Skip("IPG_LLM_URL not set")
	}
	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "live.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	settings := NewSettingsService(st)
	if _, err := settings.SaveConnection(ctx, ConnectionInput{BaseURL: url}); err != nil {
		t.Fatal(err)
	}
	chat := NewChatService(st, settings, NewModelQueue())
	saveTrackerOptions(ctx, st, TrackerOptions{})
	mo := defaultMemoryOptions()
	mo.Auto = false
	saveMemoryOptions(ctx, st, mo)

	w, _ := st.CreateWorld(ctx, "Varra", "A harsh mountain kingdom.")
	aria, _ := st.CreateCharacter(ctx, w.ID, store.CharacterFields{Name: "Aria", Description: "A sellsword.",
		Strengths: []string{"athletics", "swordplay"}, Weaknesses: []string{"afraid of heights"}}, "")
	st.SetPlayer(ctx, w.ID, aria.ID)
	odo, _ := st.CreateCharacter(ctx, w.ID, store.CharacterFields{Name: "Odo", Description: "A burly caravan guard.",
		Strengths: []string{"brawling"}}, "")

	v, err := chat.Send(ctx, w.ID, "*The bridge is gone. I back up, take a running start and leap for the far ledge of the chasm.*", NarratorID)
	if err != nil {
		t.Fatal(err)
	}
	last := v.Messages[len(v.Messages)-1]
	t.Logf("Narrator: %s", last.Content)
	if v.Pending != nil {
		t.Logf("PLAYER ROLL ASKED: %+v", *v.Pending)
		v, err = chat.ResolveRoll(ctx, w.ID, true)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("after rolling:\n%s", v.Messages[len(v.Messages)-1].Content)
	} else {
		t.Logf("no player roll asked")
	}

	chat.SetPresent(ctx, w.ID, odo.ID, true)
	v, err = chat.Send(ctx, w.ID, "Odo! A bandit is charging you with an axe!", odo.ID)
	if err != nil {
		t.Fatal(err)
	}
	last = v.Messages[len(v.Messages)-1]
	t.Logf("Odo: %s", last.Content)
	t.Logf("NPC roll resolved: %v", strings.Contains(last.Content, "[🎲 "))
}

// TestLiveAttemptRoll measures how often a real model asks for the player's roll when their
// line attempts something, with the reminder last in the prompt (prompt.AttemptRule) and
// without it: the same plan sent twice, the reminder cut from one. A miss is the model's
// choice, so this logs rates and fails only if the reminder makes things worse.
// IPG_ATTEMPT_RUNS sets the samples per line (default 3).
func TestLiveAttemptRoll(t *testing.T) {
	r := newLiveRig(t, TrackerOptions{}, false)
	runs := 3
	if n, err := strconv.Atoi(os.Getenv("IPG_ATTEMPT_RUNS")); err == nil && n > 0 {
		runs = n
	}
	r.st.UpdateCharacter(r.ctx, r.aria.ID, store.CharacterFields{Name: "Aria", Description: r.aria.Description,
		Strengths: []string{"stealth", "swordplay"}, Weaknesses: []string{"impatient"}})
	r.st.UpdateCharacter(r.ctx, r.odo.ID, store.CharacterFields{Name: "Odo", Description: r.odo.Description,
		Personality: "chatty, warm, gossip", Strengths: []string{"keen eye"}})
	r.say(t, store.RoleNarrator, "", "", "*The Gilded Eel is half full. Odo polishes a mug behind the long oak bar, "+
		"a ledger of debts open at his elbow and a ring of keys on his belt.*")
	lines := []string{
		"*While Odo talks, I try to read the names in his ledger without him noticing.*",
		"*I lean over the bar and try to lift the ring of keys from his belt while he turns to the shelves.*",
		"\"I'm the harbourmaster's niece,\" *I lie, hoping he'll give me the room for free.*",
		"*Intento leer de reojo el libro de deudas sin que Odo se dé cuenta.*",
	}
	client := r.settings.llmClient()
	asked := map[bool]int{}
	total := 0
	for _, line := range lines {
		r.say(t, store.RolePlayer, "Aria", r.aria.ID, line)
		loaded, err := r.chat.load(r.ctx, r.w.ID)
		if err != nil {
			t.Fatal(err)
		}
		odo, _ := loaded.find(r.odo.ID)
		plan := r.chat.buildPlan(r.ctx, genRequest{sc: loaded, sp: speaker{char: &odo}, history: loaded.msgs})
		rule := prompt.AttemptRule("Aria")
		if !strings.Contains(plan.chat.Messages[len(plan.chat.Messages)-1].Content, rule) {
			t.Fatalf("no reminder for %q", line)
		}
		for _, on := range []bool{false, true} {
			req := plan.chat
			req.Messages = slices.Clone(plan.chat.Messages)
			if !on {
				last := &req.Messages[len(req.Messages)-1]
				last.Content = strings.TrimSpace(strings.Replace(last.Content, rule, "", 1))
			}
			for range runs {
				res, err := client.Chat(r.ctx, req)
				if err != nil {
					t.Fatal(err)
				}
				_, m, ok := dice.Split(res.Text)
				if ok {
					asked[on]++
				}
				t.Logf("reminder=%v roll=%v %s | %.160q", on, ok, m.Action, res.Text)
			}
		}
		total += runs
		// The next line follows on from a reply, as in play.
		r.say(t, store.RoleCharacter, "Odo", r.odo.ID, "*Odo glances up from the mug.* \"Something I can do for you?\"")
	}
	t.Logf("asked for a roll: without the reminder %d/%d, with it %d/%d", asked[false], total, asked[true], total)
	if asked[true] < asked[false] {
		t.Errorf("the reminder made rolls rarer: %d vs %d", asked[true], asked[false])
	}
}
