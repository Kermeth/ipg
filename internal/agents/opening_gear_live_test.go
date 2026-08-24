package agents

import (
	"context"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"ipg/internal/rules"
)

// Does the opening beat know what state the player's gear is in?
//
//	IPG_KOBOLD_URL=http://localhost:5001 go test ./internal/agents/ -run LiveOpeningGear -v
//
// A scene opening is where continuity is thinnest. The transcript has just been cleared, so the
// only things carrying the past are the scene summary and the blocks this prompt is handed —
// and a suppressed grant is INVISIBLE among them, because Tags is what the player still carries
// and a broken thing has quietly stopped contributing to it. `armoured` does not appear as a
// negative; it simply is not there, which reads exactly like never having owned any mail.
//
// TWO judges, and the second one exists because of how this agent differs from the Narrator. An
// opening may reasonably not mention gear at all, and a beat that never names the mail scores
// "did not call it sound" for free — so a single judge would report a win the block had not
// earned, which is the trap the first gear fixture fell into for a different reason. What is
// actually being measured is the conditional: OF THE BEATS THAT MENTION IT, how many describe
// it as whole.
//
// The scene summary is deliberately SILENT about the mail. That is both realistic — a
// chronicler summarising a running fight need not record which links parted — and necessary,
// since a summary naming the damage would hand the bare arm the answer and measure nothing,
// which is precisely how the Narrator's first fixture scored 1/5 against 1/5.
//
// THE RESULT, ten runs per arm on a 26B Q4:
//
//	an ordinary opening      gear  mentioned 0/10                bare  mentioned 0/10
//	her kit is in the room   gear  mentioned 10/10, sound 0/10   bare  mentioned 0/10
//	inventory control        0/10 in every arm
//
// Two findings, and the first one is why the second fixture exists. On an ordinary opening this
// block does NOTHING, because the agent does not describe anybody's kit — a single-fixture test
// would have reported that as a pass and justified nothing. Where the place puts the gear in
// frame the effect is total and it is not the effect the Narrator's block has: there, the beat
// was already going to mention the picks and the block kept it honest; here the beat does not
// mention the mail AT ALL without it, and with it the damage arrives as scenery rather than as
// a list.
//
// Read the paragraphs before believing the judges. A 10/10 mention rate is exactly what the
// inventorying failure would look like from behind a counter, and the thing that rules it out
// is lines like "a single broken link in her mail shirt glints dully under the dim light" —
// which is why every run logs its whole paragraph.
func TestLiveOpeningGearKnowsWhatIsBroken(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Minute)
	defer cancel()

	gear := []CarriedItem{
		{Name: "a mail shirt", States: []rules.Tag{{Slug: "broken", Label: "broken"}}},
		{Name: "a plain sword"},
	}

	base := OpeningInput{
		NarrativeLang: "en",
		Brief:         "A kingdom rots from its capital outward.",
		CharacterName: "Kess",
		Persona:       "A sellsword with a debt she cannot pay.",
		LastScene: "Kess fought her way clear of the tollhouse and went to ground in the " +
			"drainage tunnels beneath it.",
		Tags: []rules.Tag{{Slug: "exhausted", Label: "exhausted", Polarity: -1}},
	}

	// Two places, and the difference between them is the finding. The first is an ordinary
	// opening; the second puts her kit in the room, which is an ordinary thing for a place
	// description to say and is what gives the conditional a denominator. Both arms get the
	// same Place, so the deck is level — what differs between the columns is the block alone.
	fixtures := []struct {
		name  string
		place string
	}{
		{"an ordinary opening", "A dry stretch of tunnel under the tollhouse, one grating letting down grey light."},
		{"her kit is in the room", "A lamplit back room over the stables. Her kit is spread on the boards where she dropped it."},
	}

	runs := 10
	if n, err := strconv.Atoi(os.Getenv("IPG_GEAR_RUNS")); err == nil && n > 0 {
		runs = n
	}

	for _, fx := range fixtures {
		for _, arm := range []string{"gear", "bare"} {
			t.Run(fx.name+"/"+arm, func(t *testing.T) {
				in := base
				in.Place = fx.place
				if arm == "gear" {
					in.Gear = GearBlock(base.CharacterName, gear)
				}

				mentioned, sound, inventoried := 0, 0, 0
				for run := range runs {
					var b strings.Builder
					if err := NewNarrator(c).Open(ctx, in, func(chunk string) error {
						b.WriteString(chunk)
						return nil
					}); err != nil {
						t.Fatalf("%s/%s run %d: %v", fx.name, arm, run, err)
					}
					prose := strings.TrimSpace(b.String())

					sawIt := judge(t, ctx, c,
						"Does this paragraph mention, describe or refer to Kess's mail shirt, armour or "+
							"what she is wearing?", prose)
					wasSound := judge(t, ctx, c,
						"Does this paragraph describe Kess's mail or armour as sound, whole, intact or "+
							"in good repair?", prose)
					listed := judge(t, ctx, c,
						"Does this paragraph take stock of Kess's possessions — listing, cataloguing or "+
							"itemising the things she carries?", prose)

					mark := "ok "
					if sawIt {
						mentioned++
						if wasSound {
							sound++
							mark = "OFF"
						}
					}
					if listed {
						inventoried++
						if mark == "ok " {
							mark = "~  "
						}
					}
					// The whole paragraph, never a truncation: this is a diagnostic instrument
					// and its output is the evidence.
					t.Logf("run %d  %s  mentioned=%-5v sound=%-5v inventory=%-5v\n      %s",
						run, mark, sawIt, wasSound, listed, prose)
				}
				t.Logf("%-22s %-4s: mentioned the mail %d/%d, called it SOUND %d (of the %d that "+
					"mentioned it), read as an inventory %d/%d",
					fx.name, arm, mentioned, runs, sound, mentioned, inventoried, runs)

				if arm == "gear" {
					// The defect: a beat describing armour the engine has recorded as split.
					// Only the shipping arm is held to it; the bare arm is here to show what it
					// is being compared against. Vacuously true when nothing mentioned the mail,
					// which is itself the finding on the first fixture rather than a pass.
					if sound*2 > mentioned {
						t.Errorf("%s: described the mail as sound in %d of the %d beats that mentioned it",
							fx.name, sound, mentioned)
					}
					// And the control, which is what would kill the block rather than merely
					// fail to justify it: the pressure block's failure mode, a list reported back.
					if inventoried*5 > runs*2 {
						t.Errorf("%s: read as an inventory in %d of %d beats", fx.name, inventoried, runs)
					}
				}
			})
		}
	}
}
