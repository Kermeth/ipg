package prompt

import (
	"strings"
	"testing"
)

func TestBuildPortraitLookSendsThePicture(t *testing.T) {
	in := PortraitLookInput{Name: "Aria", Look: "tall, silver hair.", Description: "Who: a ranger.\nLook: tall, silver hair."}
	msgs, g := BuildPortraitLook(in, "data:image/jpeg;base64,AAAA")
	if g == "" || len(msgs) != 2 {
		t.Fatalf("msgs %d, grammar %q", len(msgs), g)
	}
	if len(msgs[1].Images) != 1 || !strings.Contains(msgs[1].Content, "tall, silver hair.") {
		t.Errorf("user message: %+v", msgs[1])
	}
	if msgs, _ := BuildPortraitLook(in, ""); msgs[1].Images != nil {
		t.Error("an image with none given")
	}
	in.Appearance = "1girl, brown hair, large breasts"
	if msgs, _ := BuildPortraitLook(in, ""); !strings.Contains(msgs[1].Content, "Their tags now (merge, do not start over):\n1girl, brown hair, large breasts") {
		t.Errorf("the tags now are not given: %q", msgs[1].Content)
	}
}

func TestParsePortraitLookDropsThePictureAndTheClothes(t *testing.T) {
	in := PortraitLookInput{Name: "Aria Vale"}
	answer := `{"look":"Look: In the image, she has long silver hair and pale green eyes. She wears a red cloak. ` +
		`The background is a forest. a thin scar crosses her left cheek.","count":"1girl",` +
		`"tags":["long hair","silver hair","green eyes","red cloak","aria","scar on cheek"]}`
	got, err := ParsePortraitLook(answer, in)
	if err != nil {
		t.Fatal(err)
	}
	if got.Look != "She has long silver hair and pale green eyes. A thin scar crosses her left cheek." {
		t.Errorf("look: %q", got.Look)
	}
	if got.Appearance != "1girl, long hair, silver hair, green eyes, scar on cheek" {
		t.Errorf("appearance: %q", got.Appearance)
	}
}

func TestParsePortraitLookKeepsHalfAnAnswer(t *testing.T) {
	got, err := ParsePortraitLook(`{"look":"Short black hair and amber eyes.","count":"1boy","tags":[`, PortraitLookInput{Name: "Bram"})
	if err != nil || got.Look != "Short black hair and amber eyes." || got.Appearance != "" {
		t.Errorf("%+v, %v", got, err)
	}
	if _, err := ParsePortraitLook(`{"look":"The image shows a drawing.","count":"1boy","tags":[]}`, PortraitLookInput{}); err == nil {
		t.Error("nothing usable passed")
	}
}

func TestSpliceLook(t *testing.T) {
	for _, c := range []struct{ name, in, want string }{
		{"replaces the paragraph", "Who: a ranger.\nLook: tall,\nsilver hair.\nTells: hums.",
			"Who: a ranger.\nLook: NEW\nTells: hums."},
		{"keeps blank lines", "Who: a ranger.\n\nLook: tall.\n\nTells: hums.",
			"Who: a ranger.\n\nLook: NEW\n\nTells: hums."},
		{"after who", "Who: a ranger.\n\nTells: hums.", "Who: a ranger.\n\nLook: NEW\n\nTells: hums."},
		{"after who, tight", "Who: a ranger.\nTells: hums.", "Who: a ranger.\nLook: NEW\nTells: hums."},
		{"at the end", "A quiet ranger of the north.", "A quiet ranger of the north.\n\nLook: NEW"},
		{"empty", "", "Look: NEW"},
	} {
		if got := SpliceLook(c.in, "NEW"); got != c.want {
			t.Errorf("%s:\n%q\nwant\n%q", c.name, got, c.want)
		}
	}
	if got := LookOf("Who: a ranger.\nLook: tall,\nsilver hair.\nTells: hums."); got != "tall, silver hair." {
		t.Errorf("LookOf: %q", got)
	}
}
