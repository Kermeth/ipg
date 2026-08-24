package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"ipg/internal/store"
)

// add writes one summary covering a turn range, so a test reads as the timeline it is.
func addSummary(t *testing.T, st *store.Store, campaignID, level string, from, to int, text string) {
	t.Helper()
	if _, err := st.AddSummary(context.Background(), store.Summary{
		CampaignID: campaignID, Level: level,
		CoversFrom: from, CoversTo: to, Text: text,
	}); err != nil {
		t.Fatal(err)
	}
}

func rollupFixture(t *testing.T) (*store.Store, *SessionService, store.Campaign) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "ipg.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })

	c, _, err := st.CreateCampaign(context.Background(), store.NewCampaign{
		Name: "C", CharacterName: "Trancos",
	})
	if err != nil {
		t.Fatal(err)
	}
	return st, NewSessionService(st, NewSettingsService(st), newModelQueues()), c
}

func texts(sums []store.Summary) string {
	out := make([]string, 0, len(sums))
	for _, s := range sums {
		out = append(out, s.Text)
	}
	return strings.Join(out, "|")
}

// The layering is the correctness point, not a refinement: once five scenes are folded into a
// chapter, handing the Narrator BOTH would say the same events twice at two levels of detail,
// which is worse than either alone — a model reading a compressed account beside its own source
// treats them as two separate stretches of history.
func TestStorySoFarNeverTellsTheSameStretchTwice(t *testing.T) {
	st, session, c := rollupFixture(t)
	ctx := context.Background()

	// Five scenes, folded into one chapter, then two more scenes since.
	for i, span := range [][2]int{{0, 9}, {10, 19}, {20, 29}, {30, 39}, {40, 49}} {
		addSummary(t, st, c.ID, store.LevelScene, span[0], span[1], "scene"+string(rune('1'+i)))
	}
	addSummary(t, st, c.ID, store.LevelSession, 0, 49, "chapter1")
	addSummary(t, st, c.ID, store.LevelScene, 50, 59, "scene6")
	addSummary(t, st, c.ID, store.LevelScene, 60, 69, "scene7")

	got := texts(session.storySoFar(ctx, c.ID))
	if got != "chapter1|scene6|scene7" {
		t.Fatalf("storySoFar = %q, want chapter1|scene6|scene7", got)
	}
}

// And one level further up: an arc absorbs its chapters, which have already absorbed their
// scenes, so the whole pyramid reaches the prompt exactly once.
func TestStorySoFarLayersArcsOverChapters(t *testing.T) {
	st, session, c := rollupFixture(t)
	ctx := context.Background()

	addSummary(t, st, c.ID, store.LevelScene, 0, 9, "buried-scene")
	addSummary(t, st, c.ID, store.LevelSession, 0, 49, "buried-chapter")
	addSummary(t, st, c.ID, store.LevelArc, 0, 199, "arc1")
	addSummary(t, st, c.ID, store.LevelSession, 200, 249, "chapter5")
	addSummary(t, st, c.ID, store.LevelScene, 250, 259, "scene26")

	got := texts(session.storySoFar(ctx, c.ID))
	if got != "arc1|chapter5|scene26" {
		t.Fatalf("storySoFar = %q, want arc1|chapter5|scene26", got)
	}
}

// A campaign with nothing folded yet reads exactly as it did before the pyramid existed.
func TestStorySoFarIsJustScenesAtFirst(t *testing.T) {
	st, session, c := rollupFixture(t)
	ctx := context.Background()

	// Turn zero is a REAL turn, which is why the boundary sentinel is -1 rather than 0: with 0
	// the first scene of every campaign would be silently dropped from every prompt.
	addSummary(t, st, c.ID, store.LevelScene, 0, 9, "first")
	addSummary(t, st, c.ID, store.LevelScene, 10, 19, "second")

	got := texts(session.storySoFar(ctx, c.ID))
	if got != "first|second" {
		t.Fatalf("storySoFar = %q, want first|second", got)
	}
}

// The story block is bounded whatever the campaign's length. That is the whole argument for
// folding: six scene summaries is a memory of six scenes forever, while the pyramid covers up
// to eighty-one in about the same number of tokens.
func TestStorySoFarIsBounded(t *testing.T) {
	st, session, c := rollupFixture(t)
	ctx := context.Background()

	turn := 0
	for i := 0; i < 40; i++ {
		addSummary(t, st, c.ID, store.LevelScene, turn, turn+9, "scene")
		turn += 10
	}
	for i := 0; i < 12; i++ {
		addSummary(t, st, c.ID, store.LevelSession, i*50, i*50+49, "chapter")
	}
	for i := 0; i < 9; i++ {
		addSummary(t, st, c.ID, store.LevelArc, i*200, i*200+199, "arc")
	}

	got := session.storySoFar(ctx, c.ID)
	if len(got) > ArcsShown+SessionShown+ScenesShown {
		t.Fatalf("storySoFar returned %d entries, want at most %d",
			len(got), ArcsShown+SessionShown+ScenesShown)
	}
}

// The fold is a no-op until enough has accumulated, and it must be: firing early would spend a
// generation to compress two scenes into something no shorter than they already were. Checked
// without a model, because the threshold is decided before any call is made.
func TestFoldWaitsForEnough(t *testing.T) {
	st, session, c := rollupFixture(t)
	ctx := context.Background()

	for i := 0; i < SessionEvery-1; i++ {
		addSummary(t, st, c.ID, store.LevelScene, i*10, i*10+9, "scene")
	}
	// A nil client would panic if the threshold were met, so reaching the end IS the assertion.
	if wrote := session.rollUp(ctx, nil, c.ID, c); len(wrote) != 0 {
		t.Fatalf("rollUp wrote %v with only %d scenes", wrote, SessionEvery-1)
	}
}

// lastCovered is the boundary every fold is measured against, so an empty level has to answer
// "before everything" rather than "turn zero".
func TestLastCoveredIsBeforeTurnZeroWhenEmpty(t *testing.T) {
	st, session, c := rollupFixture(t)
	ctx := context.Background()

	if got := session.lastCovered(ctx, c.ID, store.LevelSession); got != -1 {
		t.Errorf("lastCovered on an empty level = %d, want -1", got)
	}
	addSummary(t, st, c.ID, store.LevelSession, 0, 49, "chapter1")
	if got := session.lastCovered(ctx, c.ID, store.LevelSession); got != 49 {
		t.Errorf("lastCovered = %d, want 49", got)
	}
}
