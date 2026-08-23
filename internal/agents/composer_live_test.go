package agents

import (
	"context"
	"strings"
	"testing"
	"time"
)

// Live composition of real notes. Skipped unless IPG_KOBOLD_URL is set:
//
//	IPG_KOBOLD_URL=http://localhost:5001 go test ./internal/agents/ -run LiveComposer -v
//
// The unit tests prove a reply is validated correctly. Only this proves a small quantized
// model produces one worth validating, and it is the only place three specific failures of
// this shape can be seen at all:
//
//  1. Inventing. Every field has an escape hatch in the grammar and the prompt says to use it,
//     but a model asked to describe somebody will describe them whether or not the notes did.
//     The sketches below deliberately say nothing about some fields.
//  2. Filing into the wrong column — a fear written into Beliefs is not a parse error, it is
//     just wrong, and nothing but reading the output catches it.
//  3. The time. This is the largest generation in the app; composerMaxTokens is set against
//     what this test reports.
func TestLiveComposerFilesNotesIntoFields(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()

	sketches := []struct {
		name  string
		notes string
		// filled are fields the notes plainly cover, and blank are fields they say nothing
		// about. Matched loosely on the first and strictly on the second: a missing field is a
		// shrug, an invented one is a lie the author will believe.
		filled []string
		blank  []string
	}{{
		name: "Torvin",
		notes: "Torvin. Blacksmith, third generation at the Hollow Forge until he lost it to the " +
			"guild over a debt he never signed for. Burned badly as a boy and will not stand near " +
			"an open flame. Talks in short sentences, keeps working while you talk. Thick through " +
			"the shoulders, two fingers short on the left hand. Wants the forge back.",
		filled: []string{"appearance", "manner", "background", "fears"},
		blank:  []string{"secrets"},
	}, {
		name: "Aria",
		notes: "Aria - grew up in the counting houses, could read a ledger before she could ride. " +
			"Small, quick, always half a step towards the door. Never sleeps in the same inn twice. " +
			"Believes every lock has a price and every guard has a brother. Nobody knows she still " +
			"writes to her father.",
		filled: []string{"appearance", "beliefs", "background"},
		blank:  []string{},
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
				for _, key := range tc.blank {
					if v := strings.TrimSpace(byName[key]); v != "" {
						// The one failure worth failing the build over: an invented field
						// reads as though the author wrote it.
						t.Errorf("run %d: %q was invented — the notes say nothing about it: %q",
							run, key, v)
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
