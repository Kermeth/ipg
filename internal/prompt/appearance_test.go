package prompt

import (
	"strings"
	"testing"
)

func TestParseAppearanceKeepsOnlyLastingLook(t *testing.T) {
	in := AppearanceInput{Name: "Aria Vale - The Lost Heir", Description: "Look: tall, silver hair."}
	got, err := ParseAppearance(`Sure! {"count": "1girl", "tags": ["Silver_Hair", "long hair", "aria", "green eyes",
		"black dress", "smile", "tall", "pointy ears", "green eyes", "a very long sentence about her past life", "upper body", "1girl"]}`, in)
	if err != nil {
		t.Fatal(err)
	}
	want := "1girl, silver hair, long hair, green eyes, tall, pointy ears"
	if got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

// Read from one picture, a model also tags what that picture happens to show; the look is
// what they always look like (a portrait read once kept such a tag).
func TestAppearanceDropsWhatOnePictureShows(t *testing.T) {
	got, err := appearanceTags("1girl", []string{"dark elf", "white hair", "midriff visible",
		"shoulders exposed", "see-through sleeves", "violet eyes"}, "Rhea")
	if err != nil {
		t.Fatal(err)
	}
	if want := "1girl, dark elf, white hair, violet eyes"; got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

func TestParseAppearanceRecoversTruncatedAndRefusesEmpty(t *testing.T) {
	got, err := ParseAppearance(`{"count": "1boy", "tags": ["short hair", "scar on cheek", "brown ey`, AppearanceInput{Name: "Bram"})
	if err != nil || !strings.HasPrefix(got, "1boy, short hair, scar on cheek") {
		t.Errorf("truncated: %q %v", got, err)
	}
	if _, err := ParseAppearance(`{"count": "1girl", "tags": ["red dress", "smiling"]}`, AppearanceInput{}); err == nil {
		t.Error("only clothing and expressions should be no appearance")
	}
	if _, err := ParseAppearance("no idea", AppearanceInput{}); err == nil {
		t.Error("prose should be no appearance")
	}
}
