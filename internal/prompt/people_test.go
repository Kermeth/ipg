package prompt

import "testing"

func TestParsePeopleGuards(t *testing.T) {
	cands := []PlaceCandidate{
		{Title: "Lady Mira Vance", Keys: []string{"Mira"}},
		{Title: "The Thieves' Guild", Keys: []string{"guild"}},
		{Title: "Odo", Keys: []string{"Odo"}},
		{Title: "City Guards", Keys: []string{"guards"}},
		{Title: "", Keys: []string{"Hollis"}},
		{Title: "Einhasad", Keys: []string{"Einhasad"}},
		{Title: "Grassy, Woody, Bricky", Keys: []string{"Grassy", "Woody"}},
	}
	got, err := ParsePeople("```json\n"+`{"entries":[
		{"i":"0","person":"yes","name":"Mira Vance","at":"\"Blackwater\""},
		{"i":1,"person":true,"name":"Garrick","at":""},
		{"i":2,"person":true,"name":"Odo","at":"Odo"},
		{"i":2,"person":false},
		{"i":3,"person":true,"name":"the guards","at":""},
		{"i":4,"person":true,"name":"","at":""},
		{"i":5,"person":true,"name":"Einhasad's temple"},
		{"i":6,"person":true,"name":"Grassy, Woody, Bricky"},
		{"i":9,"person":true,"name":"Nobody"}]}`+"\n```", cands)
	if err != nil {
		t.Fatal(err)
	}
	if a := got[0]; !a.Person || a.Name != "Mira Vance" || a.At != "Blackwater" {
		t.Errorf("Mira = %+v", a)
	}
	if got[1].Person {
		t.Errorf("a name the entry does not hold: %+v", got[1])
	}
	if a := got[2]; !a.Person || a.At != "" {
		t.Errorf("Odo = %+v (first answer wins, not at himself)", a)
	}
	if got[3].Person {
		t.Errorf("a group: %+v", got[3])
	}
	if got[4].Person {
		t.Errorf("no name and no title: %+v", got[4])
	}
	if got[5].Person {
		t.Errorf("a possessive: %+v", got[5])
	}
	if got[6].Person {
		t.Errorf("three people as one: %+v", got[6])
	}
	if _, ok := got[9]; ok {
		t.Error("unknown index kept")
	}
	if _, err := ParsePeople("no idea", cands); err == nil {
		t.Error("no answer accepted")
	}
}
