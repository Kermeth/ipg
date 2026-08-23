package agents

import (
	"context"
	"os"
	"testing"

	"ipg/internal/kobold"
)

// Routing against a live model. Skipped unless IPG_KOBOLD_URL is set:
//
//	IPG_KOBOLD_URL=http://localhost:5001 go test ./internal/agents/ -run LiveRouting -v
//
// Every case here is a line an actual player typed, and the misroutes are the ones that were
// actually observed. The hard part is not telling talk from action — it is telling an action
// from the ANNOUNCEMENT of one, when both mention a sword and both are spoken aloud.
func TestLiveRoutingTellsActionFromDeclaration(t *testing.T) {
	url := os.Getenv("IPG_KOBOLD_URL")
	if url == "" {
		t.Skip("IPG_KOBOLD_URL not set")
	}
	client, err := kobold.New(url)
	if err != nil {
		t.Fatal(err)
	}
	router := NewRouter(client)
	present := []string{"Bandit", "Torvin"}

	cases := []struct {
		name  string
		input string
		want  string
	}{
		{
			// The reported misroute: bracing and talking, nothing attempted. The player was
			// given dice, a miss, and a narrated failure for an attack they never made.
			name:  "holding a stance while talking",
			input: `*I actually don't fall back and hold my sword tight against the bandit* "Go on... i'm ready to fight... and if i win you tell me why you are here..."`,
			want:  KindNPCTalk,
		},
		{
			// The same scene one turn later. This one IS an attack, and must keep its dice:
			// speech alongside an action cannot be enough to suppress a check.
			name:  "attacking while shouting",
			input: `*I take a step back and move around to attack again at the bandit as i jump over the flipped table* "Come over here!"`,
			want:  KindSkillCheck,
		},
		{
			name:  "plain question to someone present",
			input: `*I ignore Torvin and address the bandit himself* "So... tell me why are you following me?"`,
			want:  KindNPCTalk,
		},
		{
			name:  "plain attack",
			input: "I swing my sword at the bandit's shoulder.",
			want:  KindSkillCheck,
		},
		{
			name:  "drawing a weapon is preparation, not an attempt",
			input: "I draw my sword and square up to him.",
			want:  KindNarrate,
		},
		{
			name:  "threat with no action",
			input: `"Take one more step and I'll cut you down."`,
			want:  KindNPCTalk,
		},
		{
			name:  "looking around",
			input: "I look around the tavern for another way out.",
			want:  KindNarrate,
		},
		{
			name:  "sneaking is an attempt",
			input: "I slip past the guards while their backs are turned.",
			want:  KindSkillCheck,
		},
		{
			// The reported case, verbatim from a real campaign. It routed to npc_talk, the
			// healer answered in prose, and nothing rolled — so the player carried `wounded`
			// for another twenty-eight turns while two scenes described him mending.
			name:  "asking someone to heal you",
			input: `"I might need some healing..." *I let her check my wounded arm*`,
			want:  KindSkillCheck,
		},
		{
			name:  "asking someone to mend a thing",
			input: `"Can you do anything with this blade? The edge is gone." *I hold it out to Torvin*`,
			want:  KindSkillCheck,
		},
		{
			// The other half of the same rule, and the one that keeps conversation cheap.
			// Asking ABOUT a thing is not asking FOR it, and this line is from the same scene
			// as the healing one — it must stay talk.
			name:  "asking what to do next",
			input: `"What should i do then?" *I ask as i wait for her suggestion*`,
			want:  KindNPCTalk,
		},
		{
			name:  "asking about a skill rather than for it",
			input: `"Where did you learn to treat wounds like that?"`,
			want:  KindNPCTalk,
		},
	}

	// Routing is near-deterministic (temperature 0.1) but not perfectly so; three runs of
	// each case shows whether a classification is stable or a coin flip.
	const runs = 3
	failures := 0
	for _, tc := range cases {
		for i := 0; i < runs; i++ {
			got, err := router.Route(context.Background(), tc.input, present)
			if err != nil {
				t.Fatalf("%s: %v", tc.name, err)
			}
			if got.Kind != tc.want {
				failures++
				t.Errorf("%s (run %d): routed as %s (target %q), want %s",
					tc.name, i+1, got.Kind, got.Target, tc.want)
			}
		}
	}
	if failures > 0 {
		t.Logf("%d/%d routings wrong", failures, len(cases)*runs)
	}
}
