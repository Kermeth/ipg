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
		if got := StoryLanguage(text); got != want {
			t.Errorf("StoryLanguage(%q) = %q, want %q", text, got, want)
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

// A Spanish card is tidied in Spanish with its labels in English, since Go finds the "Look:"
// paragraph by its label; an English card hears nothing of either.
func TestCardCallsNameTheLanguage(t *testing.T) {
	es := TidyInput{Name: "Mira", Description: "Mira es una contrabandista del puerto que no confía en nadie. Tiene una cicatriz en la mejilla y siempre lleva un puñal en la bota."}
	msgs, _ := BuildTidy(es)
	if !strings.Contains(msgs[0].Content, "Write every text value in Spanish") || !strings.Contains(msgs[0].Content, "Look:, Tells:") ||
		!strings.Contains(msgs[1].Content, "keeping the labels") {
		t.Errorf("a Spanish card is not tidied in Spanish:\n%s\n%s", msgs[0].Content, msgs[1].Content)
	}
	msgs, _ = BuildTidy(TidyInput{Name: "Mira", Description: "Mira is a smuggler of the harbour who trusts no one. She has a scar on her cheek and keeps a knife in her boot."})
	if strings.Contains(msgs[1].Content, "keeping the labels") || !strings.Contains(msgs[0].Content, "in English") {
		t.Errorf("an English card is told otherwise:\n%s", msgs[1].Content)
	}
	msgs, _ = BuildConceive(ConceiveInput{PlayerName: "Aria", Idea: "un herrero retirado que vive en el puerto y que no habla con nadie desde la guerra",
		Traits: []string{"wants: to be forgiven by the one he wronged"}})
	if !strings.Contains(msgs[0].Content, "in Spanish") {
		t.Errorf("a Spanish idea is not conceived in Spanish:\n%s", msgs[0].Content)
	}
}

// A story reply ends on the story's language when it is not English: an English preset pulls
// a small model into English whatever the cards say. The player's latest lines decide first,
// the world and the cards next, and the model's own replies never alone.
func TestStoryReplyNamesTheLanguage(t *testing.T) {
	const rule = "[Write in Spanish, the language of this story.]"
	last := func(in Input) string {
		msgs := Build(in).Messages
		return msgs[len(msgs)-1].Content
	}

	in := baseInput()
	if s := joined(Build(in).Messages); strings.Contains(s, "Write in ") {
		t.Errorf("an English story is told its language:\n%s", s)
	}

	// A Spanish world with no Spanish line yet: the cards and the world decide.
	in = baseInput()
	in.WorldDescription = "Un puerto hundido en la niebla, donde los contrabandistas mandan más que la guardia y nadie pregunta por los barcos que llegan de noche."
	in.History = []Line{{Role: LineNarrator, Content: "The forge hisses."}}
	if got := last(in); !strings.Contains(got, rule) {
		t.Errorf("a Spanish world is not named last:\n%s", got)
	}

	// The model drifted into English, the player still writes Spanish.
	in = baseInput()
	in.History = append(in.History,
		Line{SpeakerID: "chr_t", Name: "Torvin", Role: LineCharacter, Content: "*He takes the blade and turns it in the light of the forge, frowning at the notch in the edge.* It was a good one, this. Who did that to it?"},
		Line{SpeakerID: "chr_p", Name: "Aria", Role: LinePlayer, Content: "—No es asunto tuyo. Solo dime si la puedes arreglar para mañana, que me voy con la marea."})
	if got := last(in); !strings.Contains(got, rule) {
		t.Errorf("the player's Spanish does not decide:\n%s", got)
	}

	// The player plays in English in a Spanish world: no rule.
	in.WorldDescription = "Un puerto hundido en la niebla, donde los contrabandistas mandan más que la guardia."
	in.History = append(in.History, Line{SpeakerID: "chr_p", Name: "Aria", Role: LinePlayer,
		Content: "I put the blade on the anvil and tell him that it is not his business, but that I need it by the morning."})
	if s := joined(Build(in).Messages); strings.Contains(s, "Write in ") {
		t.Errorf("an English player is told Spanish:\n%s", s)
	}
}
