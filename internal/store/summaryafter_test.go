package store

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

// SummariesAfter is what makes a rollup idempotent with no "folded" column on the row: a
// summary's turn range IS the record of what it consumed, so what is still pending at a level
// is everything starting past the newest summary of the level above.
func TestSummariesAfterSkipsWhatIsAlreadyFolded(t *testing.T) {
	ctx := context.Background()
	s, err := Open(filepath.Join(t.TempDir(), "ipg.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	c, _, err := s.CreateCampaign(ctx, NewCampaign{Name: "C", CharacterName: "Trancos"})
	if err != nil {
		t.Fatal(err)
	}

	for i, span := range [][2]int{{0, 9}, {10, 19}, {20, 29}, {30, 39}} {
		if _, err := s.AddSummary(ctx, Summary{
			CampaignID: c.ID, Level: LevelScene,
			CoversFrom: span[0], CoversTo: span[1],
			Text: "scene" + string(rune('1'+i)),
		}); err != nil {
			t.Fatal(err)
		}
	}

	// Turn zero is a real turn, so -1 is the sentinel for "everything". A 0 here would drop the
	// first scene of every campaign, silently, from every prompt that reads this.
	all, err := s.SummariesAfter(ctx, c.ID, LevelScene, -1, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 4 {
		t.Fatalf("got %d summaries after -1, want 4", len(all))
	}
	if all[0].Text != "scene1" {
		t.Errorf("oldest first: got %q, want scene1", all[0].Text)
	}

	// A chapter covering 0-19 leaves exactly the two scenes that start after it.
	pending, err := s.SummariesAfter(ctx, c.ID, LevelScene, 19, 0)
	if err != nil {
		t.Fatal(err)
	}
	got := make([]string, 0, len(pending))
	for _, p := range pending {
		got = append(got, p.Text)
	}
	if strings.Join(got, "|") != "scene3|scene4" {
		t.Errorf("pending after turn 19 = %v, want scene3 scene4", got)
	}

	// Nothing left once the boundary passes everything: a fold that consumed the lot must not
	// see its own inputs again on the next pass.
	if rest, err := s.SummariesAfter(ctx, c.ID, LevelScene, 39, 0); err != nil || len(rest) != 0 {
		t.Errorf("got %d summaries after the last, want 0 (err %v)", len(rest), err)
	}
}

// The limit keeps the RECENT ones, not the oldest. A prompt showing the six oldest scenes of a
// forty-scene campaign would be a memory frozen at the start.
func TestSummariesAfterKeepsTheRecentOnesUnderALimit(t *testing.T) {
	ctx := context.Background()
	s, err := Open(filepath.Join(t.TempDir(), "ipg.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	c, _, err := s.CreateCampaign(ctx, NewCampaign{Name: "C", CharacterName: "Trancos"})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 10; i++ {
		if _, err := s.AddSummary(ctx, Summary{
			CampaignID: c.ID, Level: LevelScene,
			CoversFrom: i * 10, CoversTo: i*10 + 9,
			Text: "scene" + string(rune('0'+i)),
		}); err != nil {
			t.Fatal(err)
		}
	}

	got, err := s.SummariesAfter(ctx, c.ID, LevelScene, -1, 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("got %d summaries, want 3", len(got))
	}
	if got[0].Text != "scene7" || got[2].Text != "scene9" {
		t.Errorf("got %q..%q, want scene7..scene9", got[0].Text, got[2].Text)
	}
}
