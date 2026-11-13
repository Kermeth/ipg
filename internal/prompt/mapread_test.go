package prompt

import (
	"testing"

	"ipg/internal/mapread"
)

func TestBuildMapTileSendsTheSection(t *testing.T) {
	msgs, g := BuildMapTile(MapTileInput{Tile: 3}, "data:image/jpeg;base64,AAAA")
	if g == "" || len(msgs) != 2 || len(msgs[1].Images) != 1 {
		t.Fatalf("%+v", msgs)
	}
	if msgs, _ := BuildMapTile(MapTileInput{}, ""); msgs[1].Images != nil {
		t.Error("an image with none given")
	}
}

func TestParseMapTile(t *testing.T) {
	got, err := ParseMapTile("```json\n"+`{"places": [{"name": "  Town of  Harrow ", "x": 397, "y": 558},`+
		`{"name": "Town of Harrow", "x": 399, "y": 559}, {"name": "X", "x": 10, "y": 10},`+
		`{"name": "Far Off", "x": 1200, "y": 10}, {"name": "Grey Marsh", "x": 575, "y": 574}]}`+"\n```", MapTileInput{})
	if err != nil {
		t.Fatal(err)
	}
	want := []mapread.Reading{{Name: "Town of Harrow", X: 397, Y: 558}, {Name: "Grey Marsh", X: 575, Y: 574}}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("%+v", got)
	}
	// An answer cut off by the token limit keeps the places it finished.
	cut, err := ParseMapTile(`{"places": [{"name": "Hill Fort", "x": 113, "y": 944}, {"name": "East Wa`, MapTileInput{})
	if err != nil || len(cut) != 1 || cut[0].Name != "Hill Fort" {
		t.Errorf("cut: %+v %v", cut, err)
	}
	if empty, err := ParseMapTile(`{"places": []}`, MapTileInput{}); err != nil || empty == nil || len(empty) != 0 {
		t.Errorf("empty: %+v %v", empty, err)
	}
	if _, err := ParseMapTile("I cannot read this map.", MapTileInput{}); err == nil {
		t.Error("prose taken for an answer")
	}
}
