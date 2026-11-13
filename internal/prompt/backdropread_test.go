package prompt

import (
	"strings"
	"testing"
)

func TestBackdropRead(t *testing.T) {
	in := BackdropReadInput{Place: "The Gilded Eel", Spots: []string{"the bar"}}
	msgs, g := BuildBackdropRead(in, "data:image/jpeg;base64,AAAA")
	if g == "" || len(msgs[1].Images) != 1 || !strings.Contains(msgs[1].Content, "the bar") {
		t.Fatalf("%+v", msgs[1])
	}
	got, err := ParseBackdropRead(`{"description": "In this image we see a tavern. A low room of smoke and lamplight. Barrels line the walls.",`+
		`"indoors": true, "spots": ["The bar", "the hearth", "the hearth", "a long table by the far window with stools", "the stair."]}`, in)
	if err != nil {
		t.Fatal(err)
	}
	if got.Description != "A low room of smoke and lamplight. Barrels line the walls." || !got.Indoors {
		t.Errorf("%+v", got)
	}
	if strings.Join(got.Spots, "|") != "the hearth|the stair" {
		t.Errorf("spots %q", got.Spots)
	}
	if _, err := ParseBackdropRead(`{"description": "The picture shows a room.", "indoors": false, "spots": []}`, in); err == nil {
		t.Error("nothing usable passed")
	}
}
