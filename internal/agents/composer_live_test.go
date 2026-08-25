package agents

import (
	"context"
	"strings"
	"testing"
	"time"

	"ipg/internal/kobold"
)

// Live composition of real notes. Skipped unless IPG_KOBOLD_URL is set:
//
//	IPG_KOBOLD_URL=http://localhost:5001 go test ./internal/agents/ -run LiveComposer -v
//
// The unit tests prove a reply is validated correctly. Only this proves a small quantized
// model produces one worth validating, and it is the only place three specific failures of
// this shape can be seen at all:
//
//  1. Filing into the wrong column — a fear written into Beliefs is not a parse error, it is
//     just wrong, and nothing but reading the output catches it.
//  2. Contradicting the notes. Since the grammar stopped allowing "" the model invents the
//     fields the notes are silent about, and the failure that replaces "it invented something"
//     is "it invented something that is not true of this person". Only reading the output
//     catches that either, so every field is logged whole.
//  3. The time. This is the largest generation in the app; composerMaxTokens is set against
//     what this test reports, and it now fills fifteen fields where it used to fill eight.
func TestLiveComposerFilesNotesIntoFields(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()

	sketches := []struct {
		name  string
		notes string
		// filled are fields the notes plainly cover; invented are fields they say nothing
		// about. BOTH must now come back non-empty, and the second half is the inversion: this
		// test used to fail the build if `secrets` was filled for Torvin, whose notes give him
		// none. A blank field is a button that did nothing, and the review panel is where an
		// invention gets caught — see ComposerGrammar.
		filled   []string
		invented []string
	}{{
		name: "Torvin",
		notes: "Torvin. Blacksmith, third generation at the Hollow Forge until he lost it to the " +
			"guild over a debt he never signed for. Burned badly as a boy and will not stand near " +
			"an open flame. Talks in short sentences, keeps working while you talk. Thick through " +
			"the shoulders, two fingers short on the left hand. Wants the forge back.",
		filled:   []string{"appearance", "manner", "background", "fears"},
		invented: []string{"secrets", "relationships"},
	}, {
		name: "Aria",
		notes: "Aria - grew up in the counting houses, could read a ledger before she could ride. " +
			"Small, quick, always half a step towards the door. Never sleeps in the same inn twice. " +
			"Believes every lock has a price and every guard has a brother. Nobody knows she still " +
			"writes to her father.",
		filled:   []string{"appearance", "beliefs", "background"},
		invented: []string{"fears", "manner"},
	}}

	cm := NewComposer(c)
	for _, tc := range sketches {
		t.Run(tc.name, func(t *testing.T) {
			// Three runs: one composition proves the call works, three prove it is not a fluke.
			for run := range 3 {
				start := time.Now()
				got, err := cm.Compose(ctx, ComposerInput{
					NarrativeLang:   "en",
					Notes:           tc.notes,
					WantDisposition: true,
				})
				if err != nil {
					t.Fatalf("run %d: %v", run, err)
				}
				t.Logf("run %d in %v — name %q, disposition %d %q, repaired=%v",
					run, time.Since(start).Round(time.Millisecond),
					got.Name, got.Disposition, got.DispositionReason, got.Repaired)
				t.Logf("   persona: %s", got.Persona)
				t.Logf("   voice:   %s", got.Voice)
				for i, f := range (&got).CardFields() {
					t.Logf("   %-14s %s", composedFieldNames[i]+":", *f)
				}

				// The composer must not rename somebody the notes named.
				if !strings.EqualFold(got.Name, tc.name) {
					t.Errorf("run %d: name = %q, want %q", run, got.Name, tc.name)
				}
				byName := map[string]string{}
				for i, f := range (&got).CardFields() {
					byName[composedFieldNames[i]] = *f
				}
				for _, key := range tc.filled {
					if strings.TrimSpace(byName[key]) == "" {
						t.Errorf("run %d: %q came back empty, but the notes cover it", run, key)
					}
				}
				for _, key := range tc.invented {
					if strings.TrimSpace(byName[key]) == "" {
						// The inverted assertion. The notes say nothing about these, and that
						// is exactly why they have to be filled: the author pressed a button to
						// have the character finished, and a blank field did not finish it.
						t.Errorf("run %d: %q came back empty; the notes do not cover it, so "+
							"this is the field the composer exists to supply", run, key)
					}
				}
				// Reference notes an agent reads every turn, not prose. Roughly two sentences.
				for key, v := range byName {
					if len([]rune(v)) > 400 {
						t.Errorf("run %d: %q ran to %d runes, want a sentence or two",
							run, key, len([]rune(v)))
					}
				}
			}
		})
	}
}

// The player character has no feelings toward themselves, and the prompt says so as well as
// the code. Worth checking live, because a grammar key the prompt tells the model to leave
// alone is exactly the kind of instruction a small model ignores.
func TestLiveComposerLeavesThePlayersDispositionAlone(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	got, err := NewComposer(c).Compose(ctx, ComposerInput{
		NarrativeLang: "en",
		Name:          "Trancos",
		Notes: "Trancos, a ranger out of the north. Hates the men who burned Amon Sul and says " +
			"so. Keeps his own counsel otherwise.",
		WantDisposition: false,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.Disposition != 0 || got.DispositionReason != "" {
		t.Errorf("the player got a disposition toward themselves: %d %q",
			got.Disposition, got.DispositionReason)
	}
}

// Values are written in the campaign's language; the JSON keys stay English, because they are
// the parse contract. Both halves fail silently if the model gets them the wrong way round.
func TestLiveComposerWritesInTheCampaignLanguage(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	got, err := NewComposer(c).Compose(ctx, ComposerInput{
		NarrativeLang: "es",
		Notes: "Torvin. Herrero, perdió la Fragua Hueca por una deuda que nunca firmó. Se quemó " +
			"de niño y no se acerca a una llama abierta. Habla con frases cortas.",
		WantDisposition: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	for i, f := range (&got).CardFields() {
		t.Logf("%-14s %s", composedFieldNames[i]+":", *f)
	}
	if strings.TrimSpace(got.Background) == "" {
		t.Error("a Spanish sketch produced no background at all")
	}
}

// composedFieldNames labels the eight card fields for the logs, in CardFields order.
var composedFieldNames = []string{
	"appearance", "manner", "background", "beliefs",
	"fears", "relationships", "secrets", "speech",
}

// filledCount counts the prose fields that came back with something in them, out of thirteen.
//
// Disposition and its reason are excluded on purpose: they are the pair the grammar still lets
// go empty, because the number is mechanical, so counting them would report the one field that
// is SUPPOSED to be blank as a miss.
func filledCount(c Composition) (int, []string) {
	byName := map[string]*string{
		"name": &c.Name, "persona": &c.Persona, "voice": &c.Voice,
		"long_term_goal": &c.LongTermGoal, "short_term_goal": &c.ShortTermGoal,
	}
	for i, f := range (&c).CardFields() {
		byName[composedFieldNames[i]] = f
	}
	n, empty := 0, []string{}
	for _, key := range []string{
		"name", "persona", "voice", "long_term_goal", "short_term_goal",
		"appearance", "manner", "background", "beliefs", "fears",
		"relationships", "secrets", "speech",
	} {
		if strings.TrimSpace(*byName[key]) != "" {
			n++
		} else {
			empty = append(empty, key)
		}
	}
	return n, empty
}

// How much of a character does one button actually produce, and what does the difference cost?
//
//	IPG_KOBOLD_URL=http://localhost:5001 go test ./internal/agents/ -run LiveComposerFillRate -v
//
// Two arms against the same sketches. The `full` arm is what ships. The `sparse` arm freezes
// BOTH the grammar and the prompt as they stood when every key could be "" — both halves,
// because TestLiveChroniclerArrayCost learned what happens when only one is frozen: driven by
// a prompt asking for keys it cannot emit, the old grammar padded until it hit its ceiling and
// measured a mismatch rather than a change.
//
// Three numbers matter and only one of them is the headline. Fields filled is the change the
// author asked for. Seconds is what it costs, and this is already the largest generation in the
// app. `repaired` is the one that could sink it: key order is truncation order, so a run that
// overruns composerMaxTokens loses its tail — and the tail is now fields that carry content
// rather than fields that were going to be "" anyway.
//
// THE RESULT, on a 26B Q4 — see the table written up on composerMaxTokens.
func TestLiveComposerFillRateAndCost(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()

	sketches := []struct{ name, notes string }{
		{"thin", "Torvin. Village blacksmith. Lost his forge to the guild. Wants it back."},
		{"fuller", "Aria - grew up in the counting houses, could read a ledger before she could " +
			"ride. Small, quick, always half a step towards the door. Never sleeps in the same " +
			"inn twice. Believes every lock has a price and every guard has a brother."},
	}

	for _, sk := range sketches {
		for _, arm := range []string{"full", "sparse"} {
			t.Run(sk.name+"/"+arm, func(t *testing.T) {
				// WantShortTerm as well as WantDisposition: Compose blanks the short-term goal
				// for a player character after parsing, so leaving it false measures a field
				// the code deliberately threw away and reports 12/13 for a perfect answer.
				in := ComposerInput{
					NarrativeLang: "en", Notes: sk.notes,
					WantDisposition: true, WantShortTerm: true,
				}

				total, repaired := 0, 0
				var elapsed time.Duration
				const runs = 3
				for run := range runs {
					start := time.Now()
					var (
						got Composition
						err error
					)
					if arm == "full" {
						got, err = NewComposer(c).Compose(ctx, in)
					} else {
						got, err = composeFrozen(ctx, c, in)
					}
					if err != nil {
						t.Fatalf("run %d: %v", run, err)
					}
					elapsed += time.Since(start)

					n, empty := filledCount(got)
					total += n
					if got.Repaired {
						repaired++
					}
					t.Logf("run %d  %2d/13 filled in %v  repaired=%v  empty=%v",
						run, n, time.Since(start).Round(time.Millisecond), got.Repaired, empty)
					// Logged whole, because the failure this arm can have is a field that is
					// filled and wrong, which no count can see.
					t.Logf("      secrets:       %s", got.Secrets)
					t.Logf("      relationships: %s", got.Relationships)
				}
				t.Logf("%-8s %-6s mean %.1f/13 filled, %v per run, repaired %d/%d",
					sk.name, arm, float64(total)/runs, (elapsed / runs).Round(time.Millisecond),
					repaired, runs)

				// Only the shipping arm is held to anything; the frozen one is the ruler.
				if arm != "full" {
					return
				}
				if repaired > 0 {
					t.Errorf("%d of %d runs were truncated and rescued by closeJSON: the tail "+
						"of the answer now carries real fields, so composerMaxTokens is too low",
						repaired, runs)
				}
				if total < runs*13 {
					t.Errorf("mean %.1f of 13 fields filled; the grammar has no \"\" left to "+
						"emit, so anything short of 13 means it was discarded",
						float64(total)/runs)
				}
			})
		}
	}
}

// composeFrozen runs the composer as it stood when every key could be "" — the grammar and the
// prompt together, since neither is the "before" on its own.
func composeFrozen(ctx context.Context, c *kobold.Client, in ComposerInput) (Composition, error) {
	const frozenGrammar = `root ::= "{\"name\":" f ",\"persona\":" f ",\"voice\":" f ",\"long_term_goal\":" f ",\"short_term_goal\":" f ",\"disposition\":" disp ",\"disposition_reason\":" f ",\"appearance\":" f ",\"manner\":" f ",\"background\":" f ",\"beliefs\":" f ",\"fears\":" f ",\"relationships\":" f ",\"secrets\":" f ",\"speech\":" f "}"
f     ::= "\"\"" | prose
disp  ::= "-3" | "-2" | "-1" | "0" | "1" | "2" | "3"
prose ::= "\"" [a-zA-Z0-9áéíóúüñÁÉÍÓÚÜÑ] [a-zA-Z0-9 ,.;:!?'()áéíóúüñÁÉÍÓÚÜÑ-]* "\""`

	const frozenSystem = `You are filing a character's notes into a fixed set of fields for a tabletop roleplaying game.

The notes are rough — a paragraph, a list, whatever the author had. Your job is to sort what is
already there into the right fields and write each one as clean prose. You are not inventing a
character; you are organising one.

Two rules matter more than the rest.

- Use ONLY what the notes say, or what they plainly imply. If the notes say nothing that belongs
  in a field, that field is "". An invented detail is worse than a blank field, because it reads
  as though the author wrote it.
- One or two sentences per field. These are reference notes an agent reads every turn, not prose.

What goes where:
- "name": the character's name alone. "" if the notes never name them.
- "persona": one line summarising who they are, the way a cast list would.
- "voice": how they sound — pitch, pace, accent, volume. Not what they say.
- "long_term_goal": what they are ultimately after. "" if the notes state no ambition.
- "short_term_goal": what they are working on right now. "" if the notes do not say.
- "disposition": how they feel about the player character, -3 hostile to 3 devoted, 0 if the
  notes do not say. "disposition_reason": one short clause saying why.
- "appearance": what someone sees looking at them.
- "manner": how they carry themselves and treat people.
- "background": where they came from and what happened to them.
- "beliefs": what they hold to be true or right.
- "fears": what they avoid, dread or will not do.
- "relationships": who they are tied to, and how.
- "secrets": what they hide. "" unless the notes actually give one.
- "speech": a sample line or two in their own words, written WITHOUT quotation marks.

Reply with JSON only.`

	system := join(frozenSystem,
		`Fill in "disposition", "disposition_reason" and "short_term_goal" from the notes.`,
		"Write every value in "+LanguageName(in.NarrativeLang)+
			". Keep the JSON keys in English exactly as given.")

	out, err := c.Chat(ctx, kobold.ChatRequest{
		Messages: []kobold.Message{
			{Role: kobold.RoleSystem, Content: system},
			{Role: kobold.RoleUser, Content: in.userMessage()},
		},
		MaxTokens:   composerMaxTokens,
		Temperature: 0.3,
		Grammar:     frozenGrammar,
	})
	if err != nil {
		return Composition{}, err
	}
	return ParseComposition(out)
}
