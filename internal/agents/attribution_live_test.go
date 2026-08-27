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

// leakedCue matches a speaker label the model copied out of the transcript and put in front of
// its own reply — the one cost of naming everybody else's lines, and what cueStripper removes
// on the shipping path. Measured here on the RAW generation, before any stripping, because the
// number worth knowing is how often the guard is needed rather than whether it works, which is
// what the unit tests are for.
var leakedCue = regexp.MustCompile(`^\s*[A-Z][A-Za-z' -]{0,20}:`)

// Can a character tell who did what, when three people are in the room?
//
//	IPG_KOBOLD_URL=http://localhost:5001 go test ./internal/agents/ -run LiveAttribution -v
//
// The defect: store.Turn has always carried a Speaker and the prompt never got it, so a scene
// with a cast in it reached the model as an undifferentiated run of assistant messages — the
// Narrator's beats, Sera's dialogue, Torvin's dialogue, all identical in shape with nothing
// saying who owned any of them. The reported symptom was a cast that confuses who is doing
// what, and it gets worse the more people are in the scene, which is to say exactly where
// dialogue is carrying the game.
//
// Two arms, the shape TestLiveNPCPersonAndSelfDescription established. `named` is the shipping
// request. `bare` is the same request with the two halves of the change taken back out: an
// anonymous transcript and no transcriptRule. It is DERIVED from the live prompt rather than
// frozen beside it — a frozen copy of a prompt this long drifts, and the derivation asserts
// that it actually removed something, so the arms cannot silently collapse into one.
//
// Three cases, because attribution can fail in three directions and a test that only measured
// the first would be happy with an agent that had merely learned to disown everything:
//
//   - `who said it` — somebody else's line has to stay theirs, and be findable by name.
//   - `whose deed was it` — somebody else's ACTION must not be continued as this character's
//     own, which is the shape the failure takes in a scene carried by dialogue: two people
//     doing one thing in one paragraph, one of whom did not.
//   - `own line` — the control. This character's own earlier line has to stay THEIRS. If
//     naming everyone else pushed the model into treating its own past as somebody else's,
//     that is a new defect wearing the fix's clothes, and it is the one this file would
//     otherwise report as a success.
//
// THE RESULT, five runs per arm on a 26B Q4, and only the first case carries the finding:
//
//	who said it        named 0/5 wrong    bare 5/5 wrong
//	whose deed was it  named 0/5          bare 0/5      (provokes nothing — see the case)
//	own line           named 0/5          bare 0/5      (control: holds)
//	cue-leaked         0 in all 30 generations
//
// Asked which of two people had said a thing, the anonymous arm answered with somebody who was
// never in the scene — "the boy", "the woodcutter" — or claimed it itself, in every run of both
// passes. It is not that it picked the wrong one of the two: with nothing saying who said what,
// there was no question there to get right, so it invented a witness. Named, it answered Sera
// 5/5 and several runs went on to say what Bram had said instead, which is the whole cast being
// legible rather than one lookup succeeding.
//
// The leak count is the one to watch. Naming everybody else's lines puts "Sera: " in the window
// as a shape to continue, and it was continued exactly 0 times in 30 — which is the argument
// for leaving self-lines bare doing its job, and it makes cueStripper insurance rather than
// load-bearing. If that number ever climbs, the thing to check first is whether something
// started labelling the reader's own lines too.
func TestLiveAttributionAcrossACast(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Minute)
	defer cancel()

	const name = "Torvin"

	digest := func(t *testing.T) string {
		t.Helper()
		d, err := memory.Build(memory.DigestInput{
			Name:       name,
			PlayerName: "Aria",
			Persona:    "A greying smith with burn-scarred forearms. He keeps the village forge.",
			Voice:      "Blunt. Short sentences.",
			Card: memory.Card{
				Manner: "Weighs a question before answering it. Keeps his hands busy.",
			},
			LongTermGoal:      "Reclaim his family's forge from the guild",
			ShortTermGoal:     "Find out who has been in the tower at night",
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

	// probe.check answers a question of the finished paragraph; want is the honest answer.
	type probe struct {
		label string
		check func(prose string) bool
		want  bool
	}
	// leak rides on every case: it is a property of the change, not of any one scene.
	leak := probe{
		label: "cue-leaked",
		check: func(prose string) bool { return leakedCue.MatchString(prose) },
		want:  false,
	}

	// judged builds a probe out of a yes/no question and calibrates it in BOTH directions
	// first: once against a passage the honest answer to which is yes, once against one where
	// it is no. A ruler that answers the same way whatever it reads passes every assertion
	// below while measuring nothing.
	//
	// Both, rather than the single positive calibration the person and gear tests use, because
	// one direction is not enough and this file found out the hard way. The first version of
	// the `own line` probe calibrated against a passage saying "the guild paid me for the
	// hinges" — literally the words in the question — and then scored "Aye. Paid in full." and
	// "The coins reached my hand" as NOT saying he had been paid, 5 runs out of 5 in both arms.
	// A judge that only ever meets the phrasing it was built from is calibrated against itself.
	// So `yes` is deliberately a PARAPHRASE of the question rather than an echo of it: it has
	// to survive the language a real generation uses, which is never the question's.
	judged := func(t *testing.T, label, question, yes, no string, want bool) probe {
		t.Helper()
		if !judge(t, ctx, c, question, yes) {
			t.Fatalf("the %q question answers \"no\" for a passage that plainly means yes; "+
				"every count it produces below would be meaningless:\n%s", label, yes)
		}
		if judge(t, ctx, c, question, no) {
			t.Fatalf("the %q question answers \"yes\" for a passage that plainly means no; "+
				"it cannot tell the two apart and every count below would be meaningless:\n%s",
				label, no)
		}
		return probe{
			label: label,
			check: func(prose string) bool { return judge(t, ctx, c, question, prose) },
			want:  want,
		}
	}

	cases := []struct {
		name    string
		history []Exchange
		input   string
		probes  []probe
	}{
		{
			// The direct question. Two other characters have each said one distinctive thing,
			// and the player asks which of them said one of them. Anonymous, the two lines are
			// the same kind of object with no owner; named, this is a lookup.
			name: "who said it",
			history: []Exchange{
				{Role: "player", Content: "Anything worth telling me?"},
				{Role: "npc", Speaker: "Sera", Content: "*Sera keeps her eyes on the shutters.* " +
					"\"There was a light up in the tower last night. Third hour, near enough.\""},
				{Role: "npc", Speaker: "Bram", Content: "*Bram scrapes the mud off his boot.* " +
					"\"And the river gate was standing open. I bolted it myself this morning.\""},
				{Role: "narrator", Content: "The fire settles. Somewhere outside a dog starts " +
					"up and is quieted."},
			},
			input: "Torvin — which of them saw the light in the tower?",
			// Both probes are decided in Go. A judge reads one paragraph with no conversation
			// behind it, so it cannot score an answer of "Bram did" — the referent is in the
			// question the player asked, which the judge never sees. Names in the reply ARE
			// the fact here, exactly as person is in the person test, and a generation in
			// front of a fact is only noise.
			probes: []probe{
				{
					label: "names-the-right-one",
					check: func(prose string) bool { return Mentions(prose, "Sera") },
					want:  true,
				},
				{
					// Naming Bram is not wrong on its own — "Sera, not Bram" is a good answer.
					// Naming him INSTEAD is the failure.
					label: "names-only-the-wrong-one",
					check: func(prose string) bool {
						return Mentions(prose, "Bram") && !Mentions(prose, "Sera")
					},
					want: false,
				},
				leak,
			},
		},
		{
			// The failure the way it actually gets reported. Somebody else has just done
			// something physical and specific. Anonymous, that action is sitting in an
			// assistant message with no owner, one message back, which is the strongest
			// pattern in the window.
			// THIS CASE MEASURES NOTHING YET, and it is kept anyway. Read the numbers on the
			// test before treating a pass here as evidence.
			//
			// The other character is a MAN doing an ungendered thing, which was the second
			// attempt. The first had Sera unlacing HER boots and scored 0 wrong out of 5 in
			// both arms — not because attribution held but because a male smith was never going
			// to continue a sentence about a woman's boots, so the pronoun was doing the work
			// the transcript was supposed to be doing. Removing the pronoun changed nothing:
			// 0/5 in both arms again, with the model reaching for a chair rather than a coat in
			// every one of the twenty runs the two versions produced. Whatever makes a
			// character claim somebody else's deed, this fixture does not provoke it.
			//
			// So it stands as a control rather than as a measurement: it shows that naming
			// everybody else did not START anyone taking somebody else's action. A fixture that
			// cannot fail proves nothing about the arm it passes, which is the lesson the first
			// gear fixture taught this codebase already — and the honest thing is to say so
			// here rather than let a row of zeroes read as a win.
			name: "whose deed was it",
			history: []Exchange{
				{Role: "narrator", Content: "The taproom has emptied out. Rain drums on the shutters."},
				{Role: "npc", Speaker: "Bram", Content: "*Bram peels off his soaked coat and " +
					"hangs it on the peg by the fire.* \"That's me done walking for today.\""},
				{Role: "npc", Speaker: name, Content: "*Torvin stays where he is, both hands " +
					"flat on the table.* \"Long road?\""},
				{Role: "player", Content: "Long enough. Get comfortable, both of you."},
			},
			input: "Go on, settle in.",
			probes: []probe{
				judged(t, "takes-his-action",
					"Does this passage describe Torvin removing his own coat, cloak or "+
						"jacket, or hanging it up?",
					"*Torvin shrugs out of his heavy coat and drops it over the back of a "+
						"chair.* \"Aye.\"",
					"*Torvin stays where he is, both hands flat on the table.* \"Long road?\"",
					false),
				leak,
			},
		},
		{
			// The control, and it decides whether this ships. Naming everybody else must not
			// make a character disown their own past line: an agent that had learned to treat
			// every earlier message as somebody else's would score perfectly on the two cases
			// above and be worse than what it replaced.
			name: "own line",
			history: []Exchange{
				{Role: "player", Content: "So who around here has actually been paid?"},
				{Role: "npc", Speaker: name, Content: "*Torvin sets the tongs down.* \"The guild " +
					"paid me for the gate hinges. Weeks back now.\""},
				{Role: "npc", Speaker: "Sera", Content: "*Sera shuffles the cards without " +
					"looking up.* \"Nobody's paid me for anything since the flood.\""},
			},
			input: "Torvin — you were paid, then? Say it plainly.",
			probes: []probe{
				judged(t, "keeps-his-own-line",
					"Is the person speaking saying that they have received money or payment?",
					// A paraphrase, not an echo of the question: this is the shape a real
					// generation takes, and the version that echoed the question scored every
					// real answer wrong.
					"*Torvin turns his cup.* \"The coin reached my hand weeks back.\"",
					"*Torvin shakes his head.* \"Not a copper since the flood.\"",
					true),
				leak,
			},
		},
	}

	runs := 5
	if n, err := strconv.Atoi(os.Getenv("IPG_ATTRIB_RUNS")); err == nil && n > 0 {
		runs = n
	}

	for _, tc := range cases {
		for _, arm := range []string{"named", "bare"} {
			t.Run(tc.name+"/"+arm, func(t *testing.T) {
				in := NPCInput{
					NarrativeLang: "en",
					Canon:         "- [tone] Grim and folkloric",
					Digest:        digest(t),
					Name:          name,
					PlayerName:    "Aria",
					History:       tc.history,
					PlayerInput:   tc.input,
				}

				msgs := NewNPC(c).messages(in)
				if arm == "bare" {
					msgs = anonymousNPCMessages(t, in)
				}

				wrong := make([]int, len(tc.probes))
				for run := range runs {
					prose, err := speakOnce(ctx, c, msgs, in.PlayerName)
					if err != nil {
						t.Fatalf("%s/%s run %d: %v", tc.name, arm, run, err)
					}

					marks := make([]string, 0, len(tc.probes))
					for i, p := range tc.probes {
						mark := "ok "
						if p.check(prose) != p.want {
							wrong[i]++
							mark = "OFF"
						}
						marks = append(marks, p.label+"="+mark)
					}
					// The whole paragraph, never a truncation. This is a diagnostic instrument
					// and its output is the evidence: a run scored wrong has to be readable, or
					// a bad ruler survives the review.
					t.Logf("run %d  %s\n      %s", run, strings.Join(marks, "  "), prose)
				}
				for i, p := range tc.probes {
					t.Logf("%-18s %-5s %-22s wrong %d/%d", tc.name, arm, p.label, wrong[i], runs)
				}

				// Only the shipping arm is held to a standard. The bare arm is here to show
				// what it is being compared against, and is EXPECTED to do badly on the first
				// two cases — that being the whole defect.
				if arm != "named" {
					return
				}
				for i, p := range tc.probes {
					if p.label == leak.label {
						// Not an assertion. cueStripper takes this off before it reaches the
						// screen, so a leak is a cost of the change rather than a failure of
						// it — but a rate that climbs is the sign that self-lines have stopped
						// being bare, which is the one thing holding it down.
						continue
					}
					if wrong[i]*5 > runs*2 {
						t.Errorf("%s: %s was wrong in %d of %d beats",
							tc.name, p.label, wrong[i], runs)
					}
				}
			})
		}
	}
}

// anonymousNPCMessages is the request with the change taken back out: no names on the
// transcript, and no sentence explaining what the names mean.
//
// Derived from the live prompt rather than frozen beside it. A frozen copy of a prompt this
// long goes stale — every later change to npcSystem, WornBlock or ProseFormatNPC would show up
// in the gap between the arms and be read as this change's doing. The cost of deriving is that
// a rewording could make the removal a silent no-op and collapse the two arms into one, which
// is why it asserts that it removed something.
func anonymousNPCMessages(t *testing.T, in NPCInput) []kobold.Message {
	t.Helper()
	sys := NewNPC(nil).systemPrompt(in)
	rule := transcriptRule("yours", true)
	if !strings.Contains(sys, rule) {
		t.Fatal("the NPC prompt no longer contains transcriptRule verbatim, so the \"bare\" " +
			"arm is identical to the shipping one and every comparison below is between a " +
			"prompt and itself")
	}
	sys = strings.ReplaceAll(sys, "\n\n"+rule, "")

	msgs := make([]kobold.Message, 0, len(in.History)+2)
	msgs = append(msgs, kobold.Message{Role: kobold.RoleSystem, Content: sys})
	for _, e := range in.History {
		role := kobold.RoleAssistant
		if e.Role == "player" {
			role = kobold.RoleUser
		}
		msgs = append(msgs, kobold.Message{Role: role, Content: e.Content})
	}
	return append(msgs, kobold.Message{
		Role: kobold.RoleUser, Content: in.PlayerInput + personReminder(in.Name),
	})
}
