package imgprompt

import (
	"slices"
	"strings"
	"testing"
)

func TestPortraitPutsTheCountTagFirstAndNothingOfTheUsers(t *testing.T) {
	p := Build(Input{
		Kind:       Portrait,
		Appearance: "Long_Hair, red eyes, 1girl, freckles",
		Outfit:     "a worn leather jerkin; muddy boots.",
		Expression: "joy",
	})
	want := "1girl, long hair, red eyes, freckles, worn leather jerkin, muddy boots, happy, smile, open mouth, " +
		"portrait, upper body, looking at viewer, simple background"
	if p.Positive != want {
		t.Errorf("positive:\n got %s\nwant %s", p.Positive, want)
	}
}

func TestExpressionsMakeOneDynamicPromptAndALinePerLabel(t *testing.T) {
	p := Build(Input{Kind: Expressions, Appearance: "1boy, short hair", Labels: []string{"joy", "Anger", "joy", "smug_grin", ""}})
	if !slices.Equal(p.Labels, []string{"joy", "anger", "smug grin"}) {
		t.Fatalf("labels %v", p.Labels)
	}
	if len(p.Lines) != 3 || !strings.Contains(p.Lines[1], "angry, frown, clenched teeth") {
		t.Errorf("lines %v", p.Lines)
	}
	if !strings.Contains(p.Positive, "{happy, smile, open mouth|angry, frown, clenched teeth|smug grin}") {
		t.Errorf("dynamic prompt %q", p.Positive)
	}
	for i, l := range p.Lines {
		if got := LabelOf(l, p.Labels); got != p.Labels[i] {
			t.Errorf("LabelOf(line %d) = %q, want %q", i, got, p.Labels[i])
		}
	}
}

func TestBackdropHasNobodyAndTheHoursLight(t *testing.T) {
	p := Build(Input{Kind: Backdrop, Place: "The Gilded Gull", Description: "A smoky dockside tavern, all tar and lamplight.", Indoors: true, Minute: 22 * 60})
	for _, want := range []string{"scenery, no humans", "indoors", "night", "dim lighting", "The Gilded Gull. A smoky dockside tavern, all tar and lamplight."} {
		if !strings.Contains(p.Positive, want) {
			t.Errorf("backdrop lacks %q: %s", want, p.Positive)
		}
	}
	p = Build(Input{Kind: Backdrop, Place: "Market", Minute: -1})
	if strings.Contains(p.Positive, "day") || !strings.Contains(p.Positive, "outdoors") {
		t.Errorf("no clock: %s", p.Positive)
	}
}

func TestExpressionSetsAreDistinct(t *testing.T) {
	for a, ta := range expressionTags {
		for b, tb := range expressionTags {
			if a == b {
				continue
			}
			inside := true
			for _, x := range ta {
				inside = inside && slices.Contains(tb, x)
			}
			if inside {
				t.Errorf("%s's tags are all in %s's: LabelOf could not tell them apart", a, b)
			}
		}
		for _, x := range ta {
			if strings.ContainsAny(x, "{}|,") || x != Tag(x) {
				t.Errorf("%s has an unusable tag %q", a, x)
			}
		}
	}
	if len(expressionTags) != len(ExpressionLabels) {
		t.Errorf("%d tag sets for %d labels", len(expressionTags), len(ExpressionLabels))
	}
	for _, l := range ExpressionLabels {
		if _, ok := expressionTags[l]; !ok {
			t.Errorf("no tags for %s", l)
		}
	}
}

func TestLabelOfReadsAFinishedPrompt(t *testing.T) {
	labels := ExpressionLabels
	all := Build(Input{Kind: Expressions, Appearance: "1girl, blue eyes", Labels: labels})
	for i, l := range all.Lines {
		if got := LabelOf(l, labels); got != labels[i] {
			t.Errorf("%s read as %q", labels[i], got)
		}
	}
	if got := LabelOf("1girl, solo, standing", labels); got != "" {
		t.Errorf("no expression read as %q", got)
	}
}
