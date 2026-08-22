package main

import (
	"strings"
	"testing"

	"ipg/internal/rules"
	"ipg/internal/store"
)

// Whether somebody may answer the player unprompted is Go's decision, like every other
// question of whether rather than how — and this one is about cost as much as about pacing. A
// spontaneous answer is a second five-second generation on a server that does one thing at a
// time, so a cast that replied to everything would double the length of every turn in the game.
func TestNobodyAnswersTwiceRunning(t *testing.T) {
	narrated := []store.Turn{
		{Role: store.RolePlayer, Content: "I look around."},
		{Role: store.RoleNarrator, Content: "The lamps are out."},
		{Role: store.RolePlayer, Content: "I keep going."},
	}
	if !mayVoice(narrated, false) {
		t.Error("nobody may answer a scene where nobody has spoken")
	}

	answered := append(narrated, store.Turn{Role: store.RoleNPC, Speaker: "Torvin", Content: "Don't."})
	if mayVoice(append(answered, store.Turn{Role: store.RolePlayer, Content: "Why not?"}), false) {
		t.Error("somebody answered twice in a row")
	}
	// One beat later the world has had its say again, so somebody may have theirs.
	recovered := append(answered,
		store.Turn{Role: store.RolePlayer, Content: "Why not?"},
		store.Turn{Role: store.RoleNarrator, Content: "The stair creaks."},
		store.Turn{Role: store.RolePlayer, Content: "I climb it."},
	)
	if !mayVoice(recovered, false) {
		t.Error("the rule never lets go: a narrated beat did not clear it")
	}
}

// The player's own lines say nothing about whether anyone wants to speak — a scene is a run of
// them — so they must not be what breaks or extends the run.
func TestAPlayerLineIsNotAnAnswer(t *testing.T) {
	only := []store.Turn{
		{Role: store.RolePlayer, Content: "I wait."},
		{Role: store.RolePlayer, Content: "I wait longer."},
	}
	if !mayVoice(only, false) {
		t.Error("a transcript of nothing but the player blocked an answer")
	}
	if !mayVoice(nil, false) {
		t.Error("an empty scene blocked an answer")
	}
}

// A fight turn is already the longest in the app — the check, the enemies' round, then the
// narration — and the enemies have just acted through rules.Resolve rather than through
// anybody's voice. Somebody shouting mid-melee is worth having, but not at the price of a turn
// running past twenty seconds.
func TestNobodySpeaksUpDuringAFight(t *testing.T) {
	quiet := []store.Turn{{Role: store.RoleNarrator, Content: "The lamps are out."}}
	if mayVoice(quiet, true) {
		t.Error("a spontaneous line was allowed in the middle of a fight")
	}
	if !mayVoice(quiet, false) {
		t.Error("the same beat outside a fight was refused")
	}
}

// A voiced move is the character's to make, so its slug belongs on the character's row: the
// pacing rule reads moves back out of the transcript, and a beat recorded against the wrong
// speaker tells it the world pressed in a paragraph where nothing pressed at all.
func TestAVoicedMoveIsStoredAgainstTheOneWhoMadeIt(t *testing.T) {
	spoken := beatPlan{Move: "offer-a-deal-with-a-price", Speaker: "Torvin", NPCBeat: "Offer it, name the price."}
	if got := moveOf(spoken); got != spoken.Move {
		t.Errorf("the character's move was not stored against them: %q", got)
	}
	// The ordinary case: the world made the move, somebody merely spoke afterwards.
	narrated := beatPlan{Move: "take-away-their-footing", Speaker: "Torvin"}
	if got := moveOf(narrated); got != "" {
		t.Errorf("the world's move was stored against the character too: %q", got)
	}
}

// A retry has to find the reply to rewrite, and one player input is no longer one reply: a
// narrated beat somebody answered is two rows. The old rule looked at exactly the last two
// turns, found the answer sitting behind the narration rather than behind the player, and
// refused to retry anything at all.
func TestRetryFindsTheReplyBehindATwoRowBeat(t *testing.T) {
	scene := []store.Turn{
		{Role: store.RolePlayer, Content: "I search the desk."},
		{Role: store.RoleNarrator, Content: "The drawer sticks, then gives."},
		{Role: store.RoleNPC, Speaker: "Torvin", Content: `"You won't find it there."`},
	}

	beat, ok := lastBeat(scene)
	if !ok {
		t.Fatal("a beat that ended in an answer could not be retried")
	}
	if beat.Reply.Speaker != "Torvin" {
		t.Errorf("the wrong row is being rewritten: %+v", beat.Reply)
	}
	if scene[beat.PlayerAt].Content != "I search the desk." {
		t.Errorf("the player line behind the beat was not found: %+v", scene[beat.PlayerAt])
	}
	// The narration between the two is what the character was answering into. Recovered from
	// the transcript rather than stored, because it IS the transcript.
	if beat.Happening != "The drawer sticks, then gives." {
		t.Errorf("the beat they answered into was lost: %q", beat.Happening)
	}
}

// The ordinary beat is untouched: one player line, one narration, and no narration standing in
// between for anyone to answer into.
func TestRetryStillHandlesAPlainNarratedBeat(t *testing.T) {
	scene := []store.Turn{
		{Role: store.RolePlayer, Content: "I look around."},
		{Role: store.RoleNarrator, Content: "The lamps are out."},
	}

	beat, ok := lastBeat(scene)
	if !ok {
		t.Fatal("a plain narrated beat could not be retried")
	}
	if beat.PlayerAt != 0 || beat.Reply.Role != store.RoleNarrator {
		t.Errorf("the wrong rows were picked: %+v", beat)
	}
	if beat.Happening != "" {
		t.Errorf("a narration was handed to itself as something to answer: %q", beat.Happening)
	}
}

// A transcript ending in the player's own line is still waiting for its answer, and a scene
// that begins mid-beat has no input to pass. Both have nothing to write again.
func TestRetryRefusesWhatItCannotRewrite(t *testing.T) {
	waiting := []store.Turn{
		{Role: store.RoleNarrator, Content: "The lamps are out."},
		{Role: store.RolePlayer, Content: "I look around."},
	}
	if _, ok := lastBeat(waiting); ok {
		t.Error("a player line still waiting on an answer was offered as a retry")
	}
	// A scene opened by the Narrator: no player line behind the reply at all.
	opened := []store.Turn{
		{Role: store.RoleNarrator, Content: "Later that evening, the rain has stopped."},
		{Role: store.RoleNPC, Speaker: "Torvin", Content: `"You're up early."`},
	}
	if _, ok := lastBeat(opened); ok {
		t.Error("a beat with no player line behind it was offered as a retry")
	}
	if _, ok := lastBeat(nil); ok {
		t.Error("an empty scene was offered as a retry")
	}
}

// The wound ladder REPLACES rather than stacks, so grazed -> wounded arrives as a remove and an
// add together. Handing both to the Narrator as separate facts asks for a beat about somebody
// ceasing to be grazed AND becoming wounded — one event described as two, which reads as a
// contradiction. The add says it better, so the remove beside it is dropped.
func TestALadderStepIsOneConsequenceNotTwo(t *testing.T) {
	pc := store.Character{ID: "chr_pc", Name: "Trancos"}
	effects := []rules.Effect{
		{Op: rules.OpRemove, OwnerID: pc.ID, Slug: "grazed"},
		{Op: rules.OpAdd, OwnerID: pc.ID, Slug: "wounded", Tag: rules.Tag{Label: "wounded", Polarity: -1}},
	}

	got := consequencesOf(effects, pc, nil, "en")
	if len(got) != 1 {
		t.Fatalf("a ladder step rendered as %d consequences: %+v", len(got), got)
	}
	if got[0].Label != "wounded" || got[0].Gone {
		t.Errorf("the wrong half of the step survived: %+v", got[0])
	}
}

// A removal with nothing gained beside it is a real event on its own — a wound healed is worth
// a sentence — and its wording and polarity come from the catalog, which is the only place a
// retired tag's meaning still exists.
func TestALiftedConditionSurvivesOnItsOwn(t *testing.T) {
	pc := store.Character{ID: "chr_pc", Name: "Trancos"}
	got := consequencesOf([]rules.Effect{{Op: rules.OpRemove, OwnerID: pc.ID, Slug: "wounded"}}, pc, nil, "en")

	if len(got) != 1 {
		t.Fatalf("a healing rendered as %d consequences: %+v", len(got), got)
	}
	if !got[0].Gone || got[0].Who != "Trancos" {
		t.Errorf("the healing was not reported as one: %+v", got[0])
	}
	// The catalog is the authority on what being wounded means, so the block can say "no
	// longer wounded" rather than "has lost wounded".
	if got[0].Good {
		t.Error("a wound was treated as something good to have lost")
	}
}

// An effect carries a store id, and a prompt must never see one. Resolving names HERE rather
// than at read time is what keeps the line legible after a walk-on has been pruned — the same
// argument that put a speaker's NAME on a turn rather than their id.
func TestConsequencesAreNamedNotIdentified(t *testing.T) {
	pc := store.Character{ID: "chr_pc", Name: "Trancos"}
	guard := store.Character{ID: "chr_guard", Name: "Guard", Kind: "npc"}
	effects := []rules.Effect{
		{Op: rules.OpAdd, OwnerID: pc.ID, Slug: "wounded", Tag: rules.Tag{Label: "wounded", Polarity: -1}},
		{Op: rules.OpAdd, OwnerID: guard.ID, Slug: "armed", Tag: rules.Tag{Label: "armed", Polarity: 1}},
		// Somebody the cast no longer holds. Nothing is invented to cover for them: a beat
		// told to describe a change to a person nobody can name would name one.
		{Op: rules.OpAdd, OwnerID: "chr_gone", Slug: "wounded", Tag: rules.Tag{Label: "wounded", Polarity: -1}},
	}

	got := consequencesOf(effects, pc, []store.Character{guard}, "en")
	if len(got) != 2 {
		t.Fatalf("got %d consequences, want the two that can be named: %+v", len(got), got)
	}
	for _, c := range got {
		if strings.HasPrefix(c.Who, "chr_") {
			t.Errorf("a store id reached the prompt: %+v", c)
		}
	}
	if got[1].Who != "Guard" || !got[1].Good {
		t.Errorf("the target's gain was not reported as theirs: %+v", got[1])
	}
}
