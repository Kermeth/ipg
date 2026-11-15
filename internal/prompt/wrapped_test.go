package prompt

import "testing"

// Hosted models (OpenRouter) are not bound by the grammar and wrap their JSON in a fence or
// add a sentence after it. Every parser reading past the first "{" must take that.
func TestParsersReadWrappedJSON(t *testing.T) {
	wraps := map[string]func(string) string{
		"fenced":     func(j string) string { return "```json\n" + j + "\n```" },
		"bare fence": func(j string) string { return "```\n" + j + "\n```" },
		"trailing":   func(j string) string { return "Here it is:\n" + j + "\nHope this helps." },
	}
	for name, wrap := range wraps {
		look, err := ParsePortraitLook(wrap(`{"look": "A tall woman with silver hair.", "count": "1girl", "tags": ["silver hair", "grey eyes"]}`),
			PortraitLookInput{Name: "Aria"})
		if err != nil || look.Look == "" || look.Appearance == "" {
			t.Errorf("%s: portrait look = %+v, %v", name, look, err)
		}
		if tags, err := ParseAppearance(wrap(`{"count": "1girl", "tags": ["silver hair", "grey eyes"]}`),
			AppearanceInput{Name: "Aria"}); err != nil || tags == "" {
			t.Errorf("%s: appearance = %q, %v", name, tags, err)
		}
		if tags, err := ParseOutfit(wrap(`{"tags": ["black cloak", "leather boots"]}`),
			OutfitInput{Name: "Aria"}); err != nil || tags == "" {
			t.Errorf("%s: outfit = %q, %v", name, tags, err)
		}
		if names := ParseSplit(wrap(`{"people": [{"name": "Aria", "plays": "yes"}, {"name": "Bren", "plays": "yes"}]}`),
			"Aria & Bren"); len(names) != 2 {
			t.Errorf("%s: split = %v", name, names)
		}
	}
}
