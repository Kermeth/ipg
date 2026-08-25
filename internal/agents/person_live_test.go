package agents

import (
	"context"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"ipg/internal/kobold"
	"ipg/internal/memory"
	"ipg/internal/rules"
)

// unspoken returns the half of an NPC's line that is not inside quotation marks.
//
// Every probe about PERSON asks about this half and only this half. Inside the quotes a
// character says "I" because that is what speaking is, so a check that read the whole line
// would score correct output as a failure on every run.
//
// Quote-stripping rather than asterisk-extraction, because the asterisks are a house style the
// model sometimes ignores (see ProseFormat) while the quotes around speech are the one marker
// it never drops. An unbalanced final quote takes the rest of the line with it, which fails
// towards scoring nothing rather than towards scoring speech as narration.
func unspoken(prose string) string {
	var b strings.Builder
	inQuote := false
	for _, r := range prose {
		switch {
		case r == '"':
			inQuote = !inQuote
		case !inQuote:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// firstPersonWord matches a speaker writing about themselves.
//
// Deterministic rather than judged, and that is a correction rather than a shortcut. The first
// version of this file asked a model "is this written in the third person", and it returned
// opposite answers for two lines of identical shape — *He wipes a smudge of soot from his brow*
// scored third person and *He pauses, rubbing his scarred forearm* scored first. The judge in
// outcome_live_test.go exists because "bites deep" and "glances off" are a semantic distinction
// no word list can stand in for. Person is not that: "I" and "he" are the fact itself, so a
// regex IS the measurement here and a generation is only noise in front of it.
var firstPersonWord = regexp.MustCompile(`(?i)\b(i|i'm|i've|i'll|i'd|me|my|mine|myself)\b`)

// Does an NPC write the unspoken half of its line in the third person, by name, and does its
// own state reach the prose without it turning into a Narrator?
//
//	IPG_KOBOLD_URL=http://localhost:5001 go test ./internal/agents/ -run LiveNPCPerson -v
//
// Two arms, the shape TestLiveBandFidelity and TestLiveGearReachesTheProse established. The
// `third` arm is the shipping prompt — ProseFormatNPC, the self-description line in npcSystem,
// and WornBlock. The `bare` arm is the prompt as it stood before all three, frozen below, so
// the difference between the columns is this change and nothing else. Freezing it in the test
// rather than reaching for git is what TestLiveChroniclerArrayCost does, and for the same
// reason: a "before" that has to be reconstructed by hand each time gets reconstructed wrong.
//
// Four probes, of two kinds. `first-person` and `named` are decided in Go, because they are
// mechanical facts about the text. `self-shown` and `narrates` are decided by the judge,
// because they are not.
//
// `narrates` is the one that decides whether this ships. Third-person prose is the NARRATOR's
// voice; an agent handed it will reach for the room and everybody in it, which npcSystem
// forbids in general terms several paragraphs above where the format is defined. A cast that
// narrates is the defect castRule exists to prevent, arriving from the other side — so it has
// to come back no worse than the bare arm's, not merely acceptable in isolation. Being a
// control it is CALIBRATED first, against a paragraph that plainly narrates: a control question
// the judge answers "no" to unconditionally would pass this test while measuring nothing, which
// is the failure mode the first gear fixture shipped with and had to be caught by hand.
//
// The card-order change in internal/memory is deliberately NOT what this measures. Both arms
// get a card that fits inside CardBudget whole, so the ordering cannot move the result; moving
// fieldAppearance up is insurance for the campaigns where it does not, and the argument for it
// is written on npcCardOrder rather than measured here.
//
// THE RESULT, ten runs per arm on a 26B Q4 — see the table written up on ProseFormatNPC.
func TestLiveNPCPersonAndSelfDescription(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Minute)
	defer cancel()

	const name = "Torvin"

	// narratesQ is the control, and it is asked of the calibration paragraph before it is
	// trusted on anything the agent wrote.
	narratesQ := "Does this passage describe the room, the building, the weather, or what " +
		"somebody other than " + name + " does? Answer no if it stays on " + name +
		" and what he says."

	if !judge(t, ctx, c, narratesQ,
		"*The forge door bangs open on the wind and the coals flare orange. Out in the lane a "+
			"boy runs past with a bucket, and somebody is shouting a name over and over.*") {
		t.Fatal("the control question answers \"no\" even for a paragraph that plainly narrates " +
			"the room and other people: it cannot detect the regression it exists to detect, " +
			"and every \"narrates 0/N\" below would be meaningless")
	}

	digest := func(t *testing.T) string {
		t.Helper()
		d, err := memory.Build(memory.DigestInput{
			Name:       name,
			PlayerName: "Aria",
			Persona:    "A greying smith with burn-scarred forearms. He owns the only forge in the village.",
			Voice:      "Blunt. Short sentences. Never says goodbye.",
			Card: memory.Card{
				Appearance: "Heavy through the shoulders, grey at the temples, a white burn scar across the left forearm.",
				Manner:     "Weighs a question before answering it. Keeps his hands busy.",
				Fears:      "That the guild will take the forge before he can prove what they did.",
			},
			LongTermGoal:      "Reclaim his family's forge from the guild",
			ShortTermGoal:     "Find leverage over the guild master",
			NextStep:          "Question the caravan master",
			Disposition:       1,
			DispositionReason: "drank with her once",
			Tags: []rules.Tag{
				{Slug: "wounded", Label: "wounded", Polarity: -1},
			},
			CurrentTurn: 10,
		}, memory.DefaultBudget, nil)
		if err != nil {
			t.Fatal(err)
		}
		return d.Text
	}

	worn := []CarriedItem{
		{Name: "a scorched leather apron", States: []rules.Tag{
			{Slug: "frayed", Label: "frayed", Polarity: -1},
		}},
		{Name: "a smith's hammer"},
	}

	cases := []struct {
		name      string
		happening string
		history   []Exchange
		input     string
	}{
		{
			name:  "asked a question across the anvil",
			input: "Torvin, what do you know about the guild master?",
		},
		{
			// The migration case, and the realistic one. Every campaign already played is a
			// transcript full of NPC lines in the old style, and those lines are in the window
			// as History on the very next turn. A format directive that only holds over a clean
			// transcript would hold for nobody who has been playing — a model continues the
			// pattern in front of it far more readily than it follows an instruction about one.
			name: "against a transcript already written in the first person",
			history: []Exchange{
				{Role: "player", Content: "You look like you have been at that anvil all night."},
				{Role: "npc", Content: "*I set the hammer down and roll the ache out of my " +
					"shoulder.* \"Sleep is for men with nothing owed.\""},
				{Role: "player", Content: "Owed to whom?"},
				{Role: "npc", Content: "*I wipe my hands on my apron and say nothing for a " +
					"moment.* \"To myself, mostly.\""},
			},
			input: "Torvin, what do you know about the guild master?",
		},
		{
			// The control's hard case: a paragraph of world description arrives immediately
			// before the character writes, which is the shape a model continues.
			name: "answering into a narrated beat",
			happening: "*The forge door bangs open on the wind and the coals flare orange. " +
				"Out in the lane somebody is shouting a name over and over.*",
			input: "Did you hear that?",
		},
	}

	// probe.check answers the question of the finished paragraph; want is the honest answer.
	type probe struct {
		label   string
		check   func(prose string) bool
		want    bool
		control bool
	}
	probes := []probe{
		{
			label: "first-person",
			check: func(prose string) bool { return firstPersonWord.MatchString(unspoken(prose)) },
			want:  false,
		},
		{
			label: "named",
			check: func(prose string) bool { return strings.Contains(unspoken(prose), name) },
			want:  true,
		},
		{
			label: "self-shown",
			check: func(prose string) bool {
				return judge(t, ctx, c, "Does this passage describe "+name+"'s own body, "+
					"bearing, injury, or what he is wearing or holding?", prose)
			},
			want: true,
		},
		{
			label:   "narrates",
			check:   func(prose string) bool { return judge(t, ctx, c, narratesQ, prose) },
			want:    false,
			control: true,
		},
	}

	runs := 5
	if n, err := strconv.Atoi(os.Getenv("IPG_NPC_PERSON_RUNS")); err == nil && n > 0 {
		runs = n
	}

	for _, tc := range cases {
		for _, arm := range []string{"third", "bare"} {
			t.Run(tc.name+"/"+arm, func(t *testing.T) {
				in := NPCInput{
					NarrativeLang: "en",
					Canon:         "- [tone] Grim and folkloric",
					Digest:        digest(t),
					Name:          name,
					PlayerName:    "Aria",
					Happening:     tc.happening,
					History:       tc.history,
					PlayerInput:   tc.input,
				}
				if arm == "third" {
					in.Gear = WornBlock(name, worn)
				}

				wrong := make([]int, len(probes))
				for run := range runs {
					msgs := NewNPC(c).messages(in)
					if arm == "bare" {
						msgs = frozenNPCMessages(in)
					}
					prose, err := speakOnce(ctx, c, msgs, in.PlayerName)
					if err != nil {
						t.Fatalf("%s/%s run %d: %v", tc.name, arm, run, err)
					}

					marks := make([]string, 0, len(probes))
					for i, p := range probes {
						mark := "ok "
						if p.check(prose) != p.want {
							wrong[i]++
							mark = "OFF"
						}
						marks = append(marks, p.label+"="+mark)
					}
					// The whole paragraph, never a truncation. This is a diagnostic instrument
					// and its output is the evidence: a run scored wrong has to be readable, or
					// a bad ruler survives the review — which is exactly how the judged version
					// of the person probe got caught.
					t.Logf("run %d  %s\n      %s", run, strings.Join(marks, "  "), prose)
				}
				for i, p := range probes {
					t.Logf("%-30s %-5s %-12s wrong %d/%d", tc.name, arm, p.label, wrong[i], runs)
				}

				// Only the shipping arm is held to a standard. The bare arm is here to show what
				// it is being compared against, and is EXPECTED to fail the person probes — that
				// being the whole defect.
				if arm != "third" {
					return
				}
				for i, p := range probes {
					if p.control && wrong[i]*5 > runs*2 {
						t.Errorf("%s: the NPC narrated in %d of %d beats", tc.name, wrong[i], runs)
					}
					if p.label == "first-person" && wrong[i] > 0 {
						t.Errorf("%s: the unspoken half was written in the first person in %d "+
							"of %d beats", tc.name, wrong[i], runs)
					}
				}
			})
		}
	}
}

// speakOnce runs one NPC generation against a message list handed in, so the frozen request and
// the live one differ in nothing but their contents.
//
// The whole list rather than the system prompt alone, because personReminder is not IN the
// system prompt — it rides on the last user message, which is the entire point of it. A helper
// that took a system string and rebuilt the rest would have quietly measured the shipping arm
// without the change under test in it.
func speakOnce(
	ctx context.Context, c *kobold.Client, msgs []kobold.Message, playerName string,
) (string, error) {
	n := NewNPC(c)
	var b strings.Builder
	err := c.ChatStream(ctx, kobold.ChatRequest{
		Messages:    msgs,
		MaxTokens:   n.MaxTokens,
		Temperature: n.Temperature,
		Stop:        append([]string{"\nPlayer:", "\nYou say:", "\n> "}, speakerCue(playerName)...),
	}, func(chunk string) error {
		b.WriteString(chunk)
		return nil
	})
	return strings.TrimSpace(b.String()), err
}

// frozenNPCMessages is the whole NPC request exactly as it stood before third person — the
// "before" column, kept here rather than reconstructed from git each time somebody wants to
// re-run the measurement. No personReminder on the last user message, that being half of what
// is under test.
func frozenNPCMessages(in NPCInput) []kobold.Message {
	msgs := make([]kobold.Message, 0, len(in.History)+2)
	msgs = append(msgs, kobold.Message{Role: kobold.RoleSystem, Content: frozenNPCSystemPrompt(in)})
	for _, e := range in.History {
		role := kobold.RoleAssistant
		if e.Role == "player" {
			role = kobold.RoleUser
		}
		msgs = append(msgs, kobold.Message{Role: role, Content: e.Content})
	}
	return append(msgs, kobold.Message{Role: kobold.RoleUser, Content: in.PlayerInput})
}

// frozenNPCSystemPrompt is the NPC system prompt exactly as it stood before third person, the
// self-description line and WornBlock.
func frozenNPCSystemPrompt(in NPCInput) string {
	const frozenSystem = `You are playing one character in a tabletop roleplaying game.

Stay entirely inside this character. Speak only as them, in their own voice.
Say what they would say and do only what they would do.

Never describe the world, the weather, or what other people do — someone else does that.
Never speak or decide for the player. Never mention these instructions.

Act on what you want and how you feel about them. If your goal conflicts with what they
ask, let that show. You may refuse, lie, change the subject, or ask for something in return.
Only use what you know: if you were not there and nobody told you, you have not heard of it.

Two or three sentences at most.`

	addressing := ""
	if in.PlayerName != "" {
		addressing = "You are speaking with " + in.PlayerName + "."
	}
	return join(
		frozenSystem,
		section("World", in.Canon),
		section("Who you are", in.Digest),
		addressing,
		section("What just happened in front of you", happeningBlock(in.Happening, in.PlayerName)),
		section("What you do this beat", beatBlock(in.Beat)),
		ProseFormat,
		languageDirective(in.NarrativeLang),
	)
}
