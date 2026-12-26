package app

import (
	"testing"

	"ipg/internal/prompt"
)

// Another name for a known place is asked about, and a name the user answered stays away
// however it is spelt.
func TestSuggestedPlacesThatMayBeOne(t *testing.T) {
	f := newChatFixture(t)
	ms := NewMemoryService(f.chat)
	id := f.world.ID
	_, err := f.st.CreateLocation(f.ctx, id, "Rusty Anchor", "", 0, 0)
	must(t, err)
	note := func(names ...string) MemoryView {
		var in []prompt.Mention
		for _, n := range names {
			in = append(in, prompt.Mention{Name: n})
		}
		f.chat.notePlaces(f.ctx, id, in, []string{"Rusty Anchor"}, "")
		v, err := ms.View(f.ctx, id)
		must(t, err)
		return v
	}
	v := note("Old Mill", "rusty anchor.", "Rusty Anchor Inn", "Abandoned Mill", "Lighthouse")
	got := map[string]string{}
	for _, g := range v.Suggestions {
		got[g.Name] = v.SamePlaces[g.ID]
	}
	want := map[string]string{"Old Mill": "", "Rusty Anchor Inn": "Rusty Anchor", "Abandoned Mill": "Old Mill", "Lighthouse": ""}
	for n, w := range want {
		if s, ok := got[n]; !ok || s != w {
			t.Errorf("%s: suggested %v, same as %q, want %q", n, ok, s, w)
		}
	}
	for _, g := range v.Suggestions {
		if g.Name == "Abandoned Mill" {
			_, err = ms.DismissSuggestion(f.ctx, id, g.ID)
			must(t, err)
		}
	}
	if v = note("The abandoned mill", "the Old Mill"); len(v.Suggestions) != 3 {
		t.Errorf("a name already answered came back: %+v", v.Suggestions)
	}
}
