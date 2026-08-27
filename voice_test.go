package main

import (
	"strings"
	"testing"

	"ipg/internal/rules"
	"ipg/internal/store"
)

// How many people may answer the player unprompted is Go's decision, like every other question
// of whether rather than how — and this one is about cost as much as about pacing. A
// spontaneous answer is a five-second generation on a server that does one thing at a time.
//
// It used to be a boolean allowing exactly one, and only when the previous reply was not an
// NPC. That rationed correctly and counted wrongly: one is not a budget, it is a queue, and a
// scene with three people in it could only ever produce one voice a beat.
func TestTheVoiceBudgetIsSpentByThePreviousBeat(t *testing.T) {
	narrated := []store.Turn{
		{Role: store.RolePlayer, Content: "I look around."},
		{Role: store.RoleNarrator, Content: "The lamps are out."},
		{Role: store.RolePlayer, Content: "I keep going."},
	}
	if got := voiceSlots(narrated); got != MaxVoices {
		t.Errorf("a beat nobody spoke in bought %d voices, want %d", got, MaxVoices)
	}

	// One line last beat leaves one.
	answered := append(narrated,
		store.Turn{Role: store.RoleNPC, Speaker: "Torvin", Content: "Don't."},
		store.Turn{Role: store.RolePlayer, Content: "Why not?"})
	if got := voiceSlots(answered); got != 1 {
		t.Errorf("one answer last beat left %d slots, want 1", got)
	}

	// Two is the whole budget: a scene where everybody has just spoken is a scene where the
	// next thing said should be the player's.
	chorus := append(narrated,
		store.Turn{Role: store.RoleNPC, Speaker: "Torvin", Content: "Don't."},
		store.Turn{Role: store.RoleNPC, Speaker: "Sera", Content: "Let him."},
		store.Turn{Role: store.RolePlayer, Content: "Why not?"})
	if got := voiceSlots(chorus); got != 0 {
		t.Errorf("two answers last beat left %d slots, want 0", got)
	}

	// And one beat later the room has its voice back.
	recovered := append(chorus,
		store.Turn{Role: store.RoleNarrator, Content: "The stair creaks."},
		store.Turn{Role: store.RolePlayer, Content: "I climb it."})
	if got := voiceSlots(recovered); got != MaxVoices {
		t.Errorf("the rule never lets go: a narrated beat left %d slots", got)
	}
}

// The player's own lines say nothing about whether anyone wants to speak — a scene is a run of
// them — so they must not be what breaks or extends the run. The trailing one matters most:
// Submit appends it BEFORE any of this runs, so counting it as part of the previous beat is
// the off-by-one that made the pacing rule inert for a milestone.
func TestAPlayerLineIsNotAnAnswer(t *testing.T) {
	only := []store.Turn{
		{Role: store.RolePlayer, Content: "I wait."},
		{Role: store.RolePlayer, Content: "I wait longer."},
	}
	if got := voiceSlots(only); got != MaxVoices {
		t.Errorf("a transcript of nothing but the player left %d slots", got)
	}
	if got := voiceSlots(nil); got != MaxVoices {
		t.Errorf("an empty scene left %d slots", got)
	}
	// A scene that opens on a narrated beat has no player line behind it at all. That is one
	// beat, and somebody answering it consumed one slot of it.
	opened := []store.Turn{
		{Role: store.RoleNarrator, Content: "Later that evening, the rain has stopped."},
		{Role: store.RoleNPC, Speaker: "Torvin", Content: "You are up early."},
		{Role: store.RolePlayer, Content: "I could not sleep."},
	}
	if got := voiceSlots(opened); got != 1 {
		t.Errorf("an opening somebody answered left %d slots, want 1", got)
	}
}

// A second voice answers into the first one, and it has to be told what the first one said:
// neither row is in History, which was assembled before either existed. Without it the second
// character answers the Narrator as though nobody had spoken, which reads as two people talking
// past each other — the exact impression a second voice exists to remove.
func TestTheSecondVoiceHearsTheFirst(t *testing.T) {
	spoke := store.Turn{Role: store.RoleNPC, Speaker: "Torvin", Content: "Leave it where it is."}

	got := answeredInto("The drawer sticks, then gives.", spoke)
	if !strings.Contains(got, "The drawer sticks") {
		t.Errorf("the narration was dropped: %q", got)
	}
	// NAMED, matching how the transcript itself now reaches a prompt. A paragraph of
	// unattributed dialogue here is the anonymity transcriptMessages removes, one field over.
	if !strings.Contains(got, "Torvin: Leave it where it is.") {
		t.Errorf("the first line reached the second speaker unattributed: %q", got)
	}
	// A dialogue turn has no narration behind it, only the line that was just said.
	if got := answeredInto("", spoke); got != "Torvin: Leave it where it is." {
		t.Errorf("a bare answer was mangled: %q", got)
	}
	// And a line that never landed leaves the narration exactly as it was.
	if got := answeredInto("The drawer sticks.", store.Turn{}); got != "The drawer sticks." {
		t.Errorf("an empty answer was rendered as one: %q", got)
	}
}

// Whoever a character NAMES is who answers them, and the rule is Go's because the model could
// not answer it. An agent asked whether anybody had a reason to speak into a line measured
// INVERTED against a charged line and a dull one — nobody 5/5 on the charged one, somebody 4/5
// on the dull one — which is noise wearing a judgement's clothes. See answerBack.
func TestACharacterAnswersTheOneTheyNamed(t *testing.T) {
	present := []store.Character{
		{ID: "chr_sera", Name: "Sera Vane"},
		{ID: "chr_torvin", Name: "Torvin"},
		{ID: "chr_warden", Name: "The Warden"},
	}
	none := map[string]bool{}

	if got := namedIn(`"Tell the truth, Sera, how much did they pay you?"`, present, none); got != "Sera Vane" {
		t.Errorf("the person being spoken to was not found: %q", got)
	}
	// Article-insensitive and bounded on both sides, matching every other name comparison here.
	if got := namedIn("*He watches the warden's hands.*", present, none); got != "The Warden" {
		t.Errorf("an article-insensitive name was missed: %q", got)
	}
	// A line naming nobody is the common case and must cost nothing.
	if got := namedIn("*He sets the tongs down and says nothing.*", present, none); got != "" {
		t.Errorf("a line naming nobody produced %q", got)
	}
	// Whoever has already spoken this beat cannot be named into speaking again, or two
	// characters bounce a conversation off each other while the player watches.
	spoke := map[string]bool{"sera vane": true}
	if got := namedIn(`"Sera is lying and Torvin knows it."`, present, spoke); got != "Torvin" {
		t.Errorf("somebody who had already spoken was named again: %q", got)
	}
	// Cast order, not sentence order: tc.Present is newest-first, so a line naming two people
	// answers with the one the scene has most recently been about rather than with whichever
	// name happens to come first in the sentence.
	if got := namedIn(`"Torvin says Sera took it."`, present, none); got != "Sera Vane" {
		t.Errorf("sentence order beat cast order: %q", got)
	}
}

// Names are not enough on their own, and the number that says so is 0 of 6: two characters
// argued through the player for six turns, each about the other, and neither used the other's
// name once. Prose does not repeat proper nouns — the wayfinder learned the same thing about
// places. So the second rule is a fuse rather than a cue, PatienceLimit's shape one system over:
// somebody who has stood in the scene for SilenceLimit beats without a word gets one.
func TestSomebodyStandingSilentEventuallySpeaks(t *testing.T) {
	present := []store.Character{{ID: "chr_sera", Name: "Sera Vane"}, {ID: "chr_torvin", Name: "Torvin"}}
	none := map[string]bool{}

	// Two beats of the player talking to Sera. Torvin has been quiet, but not long enough:
	// firing here would go off on the ordinary rhythm of a conversation.
	short := []store.Turn{
		{Role: store.RolePlayer, Content: "Sera, the books."},
		{Role: store.RoleNPC, Speaker: "Sera Vane", Content: "Mine."},
		{Role: store.RolePlayer, Content: "Not any more."},
		{Role: store.RoleNPC, Speaker: "Sera Vane", Content: "We will see."},
		{Role: store.RolePlayer, Content: "Will we."},
	}
	if got := silentTooLong(short, present, none); got != "" {
		t.Errorf("the fuse went off after two beats: %q", got)
	}

	// One beat more and he has been standing there through the whole exchange.
	long := append(short,
		store.Turn{Role: store.RoleNPC, Speaker: "Sera Vane", Content: "Hand it over."},
		store.Turn{Role: store.RolePlayer, Content: "No."})
	if got := silentTooLong(long, present, none); got != "Torvin" {
		t.Errorf("somebody silent for three beats never got a word: %q", got)
	}

	// Speaking resets it, which is what stops the room becoming a queue: at most one beat in
	// three carries a patience voice for any one person.
	spoken := append(long, store.Turn{Role: store.RoleNPC, Speaker: "Torvin", Content: "Enough."},
		store.Turn{Role: store.RolePlayer, Content: "Sit down."})
	if got := silentTooLong(spoken, present, none); got != "" {
		t.Errorf("the fuse re-lit immediately for somebody who had just spoken: %q", got)
	}
	// And whoever has already spoken in the beat being built cannot be pulled back into it.
	if got := silentTooLong(long, present, map[string]bool{"torvin": true}); got != "" {
		t.Errorf("somebody was named into speaking twice in one beat: %q", got)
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

	got := consequencesOf(effects, pc, nil, store.Place{}, nil, "en")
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
	got := consequencesOf([]rules.Effect{{Op: rules.OpRemove, OwnerID: pc.ID, Slug: "wounded"}}, pc, nil, store.Place{}, nil, "en")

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

	got := consequencesOf(effects, pc, []store.Character{guard}, store.Place{}, nil, "en")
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
