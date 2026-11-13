package prompt

import "testing"

func TestPortraitOutfit(t *testing.T) {
	in := PortraitOutfitInput{Name: "Rhea"}
	msgs, g := BuildPortraitOutfit(in, "data:image/jpeg;base64,AAAA")
	if g == "" || len(msgs[1].Images) != 1 {
		t.Fatalf("%+v", msgs)
	}
	got, err := ParsePortraitOutfit(`{"outfit": "She wears a brown leather harness over sheer silk, a short teal skirt and silver armbands with little bells.",`+
		`"tags": ["leather harness", "see-through sleeves", "teal skirt", "silver armbands", "white hair", "rhea"]}`, in)
	if err != nil {
		t.Fatal(err)
	}
	if got.Outfit != "a brown leather harness over sheer silk, a short teal skirt and silver armbands" {
		t.Errorf("phrase %q", got.Outfit)
	}
	if got.Tags == "" {
		t.Errorf("tags: %+v", got)
	}
	if _, err := ParsePortraitOutfit(`{"outfit": "", "tags": []}`, in); err == nil {
		t.Error("nothing usable passed")
	}
}
