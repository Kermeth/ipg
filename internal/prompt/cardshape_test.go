package prompt

import (
	"strings"
	"testing"
)

// The tidy and conceive shapes go into the prompt only when asked, so KoboldCpp's prompts are
// unchanged; they name strengths and weaknesses as two keys and past episodes by "text".
func TestCardShapeOnlyWhenAsked(t *testing.T) {
	tidy := TidyInput{Name: "Ivo", Description: "A monk."}
	conceive := ConceiveInput{PlayerName: "Aria", Idea: "a dockhand"}
	for _, tc := range []struct {
		name  string
		build func(shape bool) string
		lore  bool
	}{
		{"tidy", func(s bool) string { tidy.Shape = s; m, _ := BuildTidy(tidy); return m[0].Content }, true},
		{"conceive", func(s bool) string { conceive.Shape = s; m, _ := BuildConceive(conceive); return m[0].Content }, false},
	} {
		plain, shaped := tc.build(false), tc.build(true)
		if strings.Contains(plain, "exactly this shape") {
			t.Errorf("%s: the shape is in the prompt without Shape", tc.name)
		}
		if !strings.HasPrefix(shaped, plain) {
			t.Errorf("%s: Shape changed more than adding the shape at the end", tc.name)
		}
		for _, want := range []string{`"strengths": ["..."], "weaknesses": ["..."]`, `"backstory": [{"text": "...", "importance": 5}]`} {
			if !strings.Contains(shaped, want) {
				t.Errorf("%s: shape lacks %q", tc.name, want)
			}
		}
		if strings.Contains(shaped, `"lore"`) != tc.lore {
			t.Errorf("%s: lore in the shape = %v, want %v", tc.name, !tc.lore, tc.lore)
		}
	}
}

// Past episodes under another key, as a bare string, or with importance as text still count.
func TestParseTidyPastUnderOtherKeys(t *testing.T) {
	answer := `{"description": "Who: a monk.", "strengths": [], "weaknesses": [], "backstory": [
		{"story": "He watched the lighthouse burn.", "importance": "8"},
		{"episode": "He took holy orders.", "importance": 4},
		"He lost his ledger once."]}`
	td, err := ParseTidy(answer)
	if err != nil {
		t.Fatal(err)
	}
	if len(td.Backstory) != 3 || td.Backstory[0].Importance != 8 || td.Backstory[2].Text != "He lost his ledger once." {
		t.Errorf("backstory = %+v", td.Backstory)
	}
}
