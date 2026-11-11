package prompt

import (
	"strings"
	"testing"
)

func TestParseOutfitKeepsTheClothesInDetail(t *testing.T) {
	in := OutfitInput{Name: "Aria Vale", Outfit: "a black dress"}
	got, err := ParseOutfit(`Here: {"tags": ["Black_Leather Corset", "long black skirt", "aria", "smile", "upper body",
		"silver choker", "long black skirt", "1girl", "a garment described in far too many words to be a tag"]}`, in)
	if err != nil {
		t.Fatal(err)
	}
	if want := "black leather corset, long black skirt, silver choker"; got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

func TestParseOutfitRecoversTruncatedAndRefusesEmpty(t *testing.T) {
	got, err := ParseOutfit(`{"tags": ["blue sailor coat", "brass buttons", "tall bo`, OutfitInput{})
	if err != nil || !strings.HasPrefix(got, "blue sailor coat, brass buttons") {
		t.Errorf("truncated: %q %v", got, err)
	}
	if _, err := ParseOutfit(`{"tags": ["smiling", "portrait"]}`, OutfitInput{}); err == nil {
		t.Error("no clothes should be no outfit")
	}
	if _, err := ParseOutfit("no idea", OutfitInput{}); err == nil {
		t.Error("prose should be no outfit")
	}
}

func TestBuildOutfitGivesTheTrackedOutfit(t *testing.T) {
	msgs, g := BuildOutfit(OutfitInput{Name: "Bram", Outfit: "a worn jerkin", Description: "Look: a sailor."})
	if g == "" || !strings.HasPrefix(msgs[0].Content, OutfitTask) || !strings.Contains(msgs[1].Content, "Wearing now: a worn jerkin") {
		t.Errorf("messages %+v", msgs)
	}
}
