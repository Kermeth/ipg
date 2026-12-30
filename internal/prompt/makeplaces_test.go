package prompt

import (
	"fmt"
	"strings"
	"testing"
)

func TestMakePlacesReadsUntrustedRooms(t *testing.T) {
	in := MakePlacesInput{Fill: true, Holder: "Crypt", Taken: []string{"Old Well"}, Idea: "bones", Size: SizeSmall}
	msgs, grammar := BuildMakePlaces(in)
	if !strings.Contains(msgs[1].Content, "none of these names: Old Well") || !strings.Contains(grammar, "){2,4}") || strings.Contains(grammar, `about\":" ws str "," ws "\"indoors\":" ws bool "," ws "\"rooms`) {
		t.Errorf("build:\n%s\n%s", msgs[1].Content, grammar)
	}
	var rooms []string
	add := func(name, from string, minutes any) {
		rooms = append(rooms, fmt.Sprintf(`{"name":%q,"about":"x","spots":["altar","Altar","a","b","c"],"indoors":"yes","from":%s,"minutes":%v}`, name, from, minutes))
	}
	add("Gate", `["Hall"]`, 0)         // the first is reached from outside alone
	add("the Old Well", `["Gate"]`, 1) // already on the map
	add("Hall", `["Gate","Gate","Hall","Nowhere"]`, 999)
	add("crypt", `[]`, 1) // the place itself
	add("Ossuary", `["Old Well"]`, `"3"`)
	add("Vault", `["Ossuary","Gate"]`, 2)
	add("Shrine", `[]`, 1)
	add("Sixth", `[]`, 1)
	got, err := ParseMakePlaces(`{"rooms":[`+strings.Join(rooms, ",")+`]}`, in)
	if err != nil {
		t.Fatal(err)
	}
	var s []string
	for _, r := range got.Rooms {
		s = append(s, fmt.Sprintf("%s%v%d", r.Name, r.From, r.Minutes))
	}
	if g := strings.Join(s, " "); g != "Gate[]1 Hall[0]60 Ossuary[1]3 Vault[2 0]2 Shrine[3]1" {
		t.Errorf("rooms = %s", g)
	}
	if r := got.Rooms[0]; len(r.Spots) != 3 || !r.Indoors {
		t.Errorf("gate = %+v", r)
	}

	one := MakePlacesInput{Idea: "a mill", Size: SizeOne}
	got, err = ParseMakePlaces(`{"name":"\"The Mill\"","about":"Turns.","indoors":false,"rooms":[{"name":"Loft"}]}`, one)
	if err != nil || got.Name != "The Mill" || len(got.Rooms) != 0 {
		t.Errorf("one place = %+v %v", got, err)
	}
	for _, bad := range []string{"", "no", `{"name":"  "}`} {
		if _, err := ParseMakePlaces(bad, one); err == nil {
			t.Errorf("%q read", bad)
		}
	}
	if _, err := ParseMakePlaces(`{"rooms":[]}`, in); err == nil {
		t.Error("a map with no rooms read")
	}
}
