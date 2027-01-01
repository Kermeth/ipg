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

func TestEverydayRoomsAreCalledWhatTheyAre(t *testing.T) {
	about := "The light is low and there is a smell of rain on the old floor."
	read := func(everyday bool, idea string, rooms ...[3]string) string {
		var raw []string
		for _, r := range rooms {
			raw = append(raw, fmt.Sprintf(`{"kind":%q,"name":%q,"about":%q,"from":[%q]}`, r[0], r[1], about, r[2]))
		}
		got, err := ParseMakePlaces(fmt.Sprintf(`{"name":"Home","about":"x","everyday":%v,"needs":["kitchen"],"rooms":[%s]}`, everyday, strings.Join(raw, ",")),
			MakePlacesInput{Idea: idea, Size: SizeMedium})
		if err != nil {
			t.Fatal(err)
		}
		var s []string
		for _, r := range got.Rooms {
			s = append(s, fmt.Sprintf("%s%v", r.Name, r.From))
		}
		return strings.Join(s, " ")
	}
	flat := [][3]string{{"living room", "The Neon Lounge", ""}, {"kitchen", "The Culinary Gallery", "The Neon Lounge"},
		{"bedroom", "Kim's Bedroom", "Living Room"}, {"bedroom", "Guest Bedroom", "The Neon Lounge"}, {"garage", "The Pit", "The Culinary Gallery"}}
	if got := read(true, "a flat over a garage called the Pit", flat...); got != "Living Room[] Kitchen[0] Kim's Bedroom[0] Guest Bedroom[0] The Pit[1]" {
		t.Errorf("a flat: %s", got)
	}
	if got := read(false, "a crypt", flat[:2]...); got != "The Neon Lounge[] The Culinary Gallery[0]" {
		t.Errorf("somewhere strange: %s", got)
	}
	about = "La luz es baja y hay un olor a lluvia en el suelo, que está muy frío por la noche."
	if got := read(true, "un piso", [3]string{"cuarto de baño", "El Rincón Azul", ""}); got != "Cuarto de baño[]" {
		t.Errorf("in Spanish: %s", got)
	}
}
