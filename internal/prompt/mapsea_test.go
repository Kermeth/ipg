package prompt

import "testing"

func TestBuildAndParseMapSea(t *testing.T) {
	msgs, g := BuildMapSea(MapSeaInput{Tile: 9, Lines: 6}, "data:image/jpeg;base64,AAAA")
	if g == "" || len(msgs[1].Images) != 1 {
		t.Fatalf("%+v", msgs)
	}
	got, err := ParseMapSea(`{"water": [2, 3, 3, 9, 0]}`, MapSeaInput{Lines: 6})
	if err != nil || len(got) != 2 || got[0] != 2 || got[1] != 3 {
		t.Errorf("%v %v", got, err)
	}
	if got, err := ParseMapSea(`{"water": []}`, MapSeaInput{Lines: 6}); err != nil || got == nil || len(got) != 0 {
		t.Errorf("empty: %v %v", got, err)
	}
	if _, err := ParseMapSea("all of them", MapSeaInput{Lines: 6}); err == nil {
		t.Error("prose taken for an answer")
	}
}
