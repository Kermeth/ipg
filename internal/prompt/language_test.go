package prompt

import (
	"strings"
	"testing"
)

func TestStoryLanguage(t *testing.T) {
	for text, want := range map[string]string{
		"*Odo se seca las manos en el delantal y sale por la puerta trasera hacia el almacén del puerto.*": "Spanish",
		"*Odo dries his hands on his apron and heads out the back door to the harbour warehouse.*":         "English",
		"—¡Corre!": "",
		"[🎲 Aria — plantar cara a los guardias (normal): 5 + 6 = 11, success]": "",
	} {
		if got := storyLanguage(text); got != want {
			t.Errorf("storyLanguage(%q) = %q, want %q", text, got, want)
		}
	}
}

func TestBackgroundCallsNameTheLanguage(t *testing.T) {
	es := []Line{{Name: "Narrator", Role: LineNarrator, Content: "Odo delata a Mira ante los guardias que entran en la taberna, y ella se levanta con la mano en el puñal."}}
	msgs, _ := BuildExtract(ExtractInput{PlayerName: "Aria", Present: []string{"Aria", "Odo", "Mira"}, Window: es})
	if !strings.Contains(msgs[0].Content, "in Spanish") || !strings.HasSuffix(msgs[1].Content, "Write every text value in Spanish.") {
		t.Errorf("extraction does not name Spanish:\n%s\n%s", msgs[0].Content, msgs[1].Content)
	}
	en := []Line{{Name: "Narrator", Role: LineNarrator, Content: "Odo points at Mira as the guards come in, and she rises with her hand on the knife at her belt."}}
	msgs, _ = BuildExtract(ExtractInput{PlayerName: "Aria", Present: []string{"Aria", "Odo", "Mira"}, Window: en})
	if !strings.Contains(msgs[0].Content, "in English") || strings.Contains(msgs[1].Content, "Write every text value") {
		t.Errorf("an English window is told otherwise:\n%s", msgs[1].Content)
	}
}
