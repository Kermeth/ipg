package prompt

import (
	"strings"
	"testing"
)

func summaryInput() SummaryInput {
	return SummaryInput{
		PlayerName: "Aria", Place: "Gilded Eel", From: "Day 2, evening", To: "Day 2, night",
		Witnesses: []string{"Aria", "Odo"},
		Events: []SummaryEvent{
			{Text: "Aria asked Odo about the hooded woman.", Characters: []string{"Aria", "Odo"}},
			{Text: "Odo said the woman was Mira, an informant.", Characters: []string{"Odo", "Mira"}},
			{Text: "Aria paid Odo two silver for a room.", Characters: []string{"Aria", "Odo"}},
			{Text: "Odo promised to wake Aria at dawn.", Characters: []string{"Odo", "Aria"}},
		},
		KnownPeople: []string{"Aria", "Odo", "Mira", "Torvin Ashdown"},
	}
}

func TestBuildSummary(t *testing.T) {
	msgs, grammar := BuildSummary(summaryInput())
	u := msgs[1].Content
	for _, want := range []string{"Place: Gilded Eel", "Time: Day 2, evening to Day 2, night", "There: Aria, Odo", "- Odo promised to wake Aria at dawn."} {
		if !strings.Contains(u, want) {
			t.Errorf("prompt lacks %q:\n%s", want, u)
		}
	}
	if !strings.Contains(msgs[0].Content, `never "you"`) || !strings.Contains(grammar, `"\"summary\":"`) {
		t.Errorf("system/grammar: %s\n%s", msgs[0].Content, grammar)
	}
}

func TestParseSummary(t *testing.T) {
	in := summaryInput()
	s := ParseSummary(`{"summary": "Aria learned from Odo that the hooded woman was Mira. Torvin watched from the door. Odo rented her a room and promised to wake her at dawn.", "keywords": ["Mira", "room", "room", "dawn"]}`, in)
	// Mira is in the events, so she may be named; Torvin was not there at all.
	if s.Text != "Aria learned from Odo that the hooded woman was Mira. Odo rented her a room and promised to wake her at dawn." {
		t.Errorf("text = %q", s.Text)
	}
	if strings.Join(s.Keywords, ",") != "Mira,room,dawn" {
		t.Errorf("keywords = %v", s.Keywords)
	}
	// Plain prose is accepted; a truncated JSON answer is recovered.
	if s := ParseSummary("Aria took a room at the Gilded Eel.", in); s.Text != "Aria took a room at the Gilded Eel." {
		t.Errorf("prose = %q", s.Text)
	}
	if s := ParseSummary(`{"summary": "Aria took a room.", "keywords": ["ro`, in); s.Text != "Aria took a room." {
		t.Errorf("truncated = %q", s.Text)
	}
	// Nothing usable: no summary.
	if s := ParseSummary(`{"summary": "", "keywords": []}`, in); s.Text != "" {
		t.Errorf("empty = %q", s.Text)
	}
	// Clipped at a sentence end.
	long := strings.Repeat("Aria and Odo talked about the harbour at length. ", 30)
	if s := ParseSummary(long, in); len([]rune(s.Text)) > MaxSummaryChars || !strings.HasSuffix(s.Text, ".") {
		t.Errorf("clip = %d chars, %q", len([]rune(s.Text)), s.Text[len(s.Text)-10:])
	}
	// Someone the events name in their text belongs to the scene, characters list or not.
	in.Events[1].Characters = []string{"Odo"}
	if s := ParseSummary("Mira was named. Aria left.", in); s.Text != "Mira was named. Aria left." {
		t.Errorf("named in the events = %q", s.Text)
	}
	// A first name alone counts for a stranger with a full name; a word inside another does not.
	if s := ParseSummary("Torvin was mentioned. Aria remembered Mirabel.", in); s.Text != "Aria remembered Mirabel." {
		t.Errorf("names = %q", s.Text)
	}
}
