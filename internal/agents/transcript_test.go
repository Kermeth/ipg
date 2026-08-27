package agents

import (
	"strings"
	"testing"

	"ipg/internal/kobold"
)

// The scene the tests below read: four people, three of whom are not the reader.
func mixedScene() []Exchange {
	return []Exchange{
		{Role: "player", Content: "Who has the key?"},
		{Role: "npc", Speaker: "Sera", Content: `*Sera turns it over.* "Since the flood."`},
		{Role: "narrator", Content: "The lamp gutters and the room shrinks around it."},
		{Role: "npc", Speaker: "Torvin", Content: `*Torvin sets down the tongs.* "Then keep it."`},
		{Role: "system", Content: "Down the stair. The Salt Cellar."},
	}
}

func contentsOf(msgs []kobold.Message) []string {
	out := make([]string, 0, len(msgs))
	for _, m := range msgs {
		out = append(out, string(m.Role)+"|"+m.Content)
	}
	return out
}

// An NPC reads everybody else by name and itself bare.
//
// The bare half is the load-bearing one and the easiest to regress: naming every line reads as
// tidier and puts the cue in front of the pattern the model is about to continue.
func TestTranscriptNamesEveryoneButTheReader(t *testing.T) {
	got := contentsOf(transcriptMessages(mixedScene(), "npc", "Torvin"))

	want := []string{
		"user|Who has the key?",
		`assistant|Sera: *Sera turns it over.* "Since the flood."`,
		"assistant|Narrator: The lamp gutters and the room shrinks around it.",
		`assistant|*Torvin sets down the tongs.* "Then keep it."`,
		"assistant|Down the stair. The Salt Cellar.",
	}
	if len(got) != len(want) {
		t.Fatalf("got %d messages, want %d:\n%s", len(got), len(want), strings.Join(got, "\n"))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("message %d:\n got %q\nwant %q", i, got[i], want[i])
		}
	}
}

// The Narrator's own beats are the bare ones, and the cast is named.
func TestTranscriptLeavesTheNarratorsOwnBeatsBare(t *testing.T) {
	got := contentsOf(transcriptMessages(mixedScene(), "narrator", ""))

	if got[2] != "assistant|The lamp gutters and the room shrinks around it." {
		t.Errorf("the Narrator's own beat was labelled: %q", got[2])
	}
	if !strings.HasPrefix(got[3], "assistant|Torvin: ") {
		t.Errorf("a character's line reached the Narrator unattributed: %q", got[3])
	}
	if !strings.HasPrefix(got[1], "assistant|Sera: ") {
		t.Errorf("a character's line reached the Narrator unattributed: %q", got[1])
	}
}

// Article-insensitive, matching every other name comparison here: an NPC stored as "The
// Warden" must not read its own past lines as somebody else's.
func TestTranscriptMatchesTheReaderArticleInsensitively(t *testing.T) {
	got := contentsOf(transcriptMessages([]Exchange{
		{Role: "npc", Speaker: "The Warden", Content: "Nothing passes tonight."},
	}, "npc", "Warden"))
	if got[0] != "assistant|Nothing passes tonight." {
		t.Errorf("the reader's own line was labelled as somebody else's: %q", got[0])
	}
}

// A row from before store.Turn.Speaker is left bare rather than labelled "NPC", which would be
// the anonymity this exists to remove, spelled differently.
func TestTranscriptLeavesAnUnattributedLineAlone(t *testing.T) {
	got := contentsOf(transcriptMessages([]Exchange{
		{Role: "npc", Content: "Shut it, you'll let the cold in."},
	}, "npc", "Torvin"))
	if got[0] != "assistant|Shut it, you'll let the cold in." {
		t.Errorf("an unattributed line was given an invented label: %q", got[0])
	}
}

// collect runs a stream through the stripper and returns what reached the far side.
func collect(chunks []string, cues ...string) string {
	var b strings.Builder
	s := newCueStripper(func(c string) error {
		b.WriteString(c)
		return nil
	}, cues...)
	for _, c := range chunks {
		_ = s.write(c)
	}
	_ = s.flush()
	return b.String()
}

func TestCueStripperTakesBackALeakedName(t *testing.T) {
	cases := []struct {
		name   string
		chunks []string
		want   string
	}{
		{
			name:   "whole cue in one chunk",
			chunks: []string{`Torvin: *he sets down the tongs.*`},
			want:   `*he sets down the tongs.*`,
		},
		{
			// The realistic shape: a cue arrives a token at a time, so the decision cannot be
			// made on the first chunk.
			name:   "cue split across chunks",
			chunks: []string{"Tor", "vin", ":", " ", `"Then keep it."`},
			want:   `"Then keep it."`,
		},
		{
			name:   "leading whitespace before the cue",
			chunks: []string{"\n\nTorvin:  ", "gone."},
			want:   "gone.",
		},
		{
			name:   "the Narrator's label",
			chunks: []string{"Narrator: The lamp gutters."},
			want:   "The lamp gutters.",
		},
		{
			// The name inside the prose is the CORRECT output — ProseFormatNPC asks for it —
			// so anything that is not a name followed by a colon must pass untouched.
			name:   "a name in ordinary prose",
			chunks: []string{"*Torvin sets down the tongs.*"},
			want:   "*Torvin sets down the tongs.*",
		},
		{
			name:   "a name and a colon inside a line, not in front of it",
			chunks: []string{`"One thing, Torvin: leave it."`},
			want:   `"One thing, Torvin: leave it."`,
		},
		{
			// The stream ended mid-cue. Held text is not a cue and must not be swallowed.
			name:   "a reply that stops inside the cue",
			chunks: []string{"Tor"},
			want:   "Tor",
		},
		{
			name:   "nothing at all",
			chunks: nil,
			want:   "",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := collect(tc.chunks, "Torvin", NarrationCue); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

// A walk-on has no name, and a stripper with no cues must be a passthrough rather than a place
// where a reply can go missing.
func TestCueStripperWithoutANameIsAPassthrough(t *testing.T) {
	if got := collect([]string{"Nothing", " passes."}, "", "  "); got != "Nothing passes." {
		t.Errorf("got %q", got)
	}
}

// The convention is only readable if the prompt states it, and only true if it states the
// right one: the Narrator never meets its own label.
func TestTranscriptRuleMatchesWhatTheAgentWillSee(t *testing.T) {
	npc := transcriptRule("yours", true)
	if !strings.Contains(npc, NarrationCue) {
		t.Errorf("an NPC is not told what %q in front of a line means:\n%s", NarrationCue, npc)
	}
	narrator := transcriptRule("your own narration", false)
	if strings.Contains(narrator, NarrationCue+" means") {
		t.Errorf("the Narrator is told about a label it can never see:\n%s", narrator)
	}
	for _, s := range []string{npc, narrator} {
		if !strings.Contains(s, "no name in front of them") {
			t.Errorf("the rule never says what a bare line is:\n%s", s)
		}
	}
}
