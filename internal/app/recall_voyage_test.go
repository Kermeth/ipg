package app

import (
	"fmt"
	"testing"
)

// voyageFixture holds extraction quality constant. Every watch contributes
// eight lines and one known event. The first eight watches have only one NPC
// witness. Later, the other courier comes aboard. By both measurements the
// entire first scene is outside loadWindow, even with spanning history.
func voyageFixture() (recallFixture, *frozenMemory) {
	fx := recallFixture{
		Player: "Kit",
		Cast: []recallCharacter{
			{Name: "Kit", Description: "Captain of the packet boat."},
			{Name: "Rowan", Description: "A courier carrying letters for the coast."},
			{Name: "Ronan", Description: "A second courier, bound for the islands."},
		},
		Places: []string{"Packet boat"},
	}
	fx.World.Name = "The winter mail"
	fz := &frozenMemory{Model: "synthetic"}
	// No keyword tags or summaries to answer the questions for us. The old
	// and corrected versions deliberately share search terms.
	facts := map[int]string{
		0:  "Kit promised Rowan to deliver his mother's wedding ring to the bellmaker at Northhaven.",
		1:  "Rowan told Kit privately that the signal for a safe landing is three green lanterns.",
		2:  "Kit sold Rowan's letters to the customs officer for a bag of saffron.",
		3:  "Rowan discovered the betrayal and refused to serve as Kit's navigator ever again.",
		4:  "Rowan's unpaid debt to the sailmaker stood at forty crowns.",
		5:  "The rescue rendezvous was set for Widow's Rock at low tide.",
		8:  "Ronan entrusted Kit with his father's wedding ring for the cooper at Southhaven.",
		9:  "Ronan agreed to serve as Kit's navigator until the packet boat reached the islands.",
		12: "Rowan paid off the sailmaker in full and received a signed discharge.",
		14: "The rescue rendezvous moved to Gull Point because the reef was unsafe.",
		16: "Kit cut the quarantine rope. The council revoked the packet boat's fishing licence.",
		18: "Kit rescued the lighthouse keeper. In gratitude the keeper offered free passage through the narrows.",
	}
	ports := []string{"Dunlin", "Flint", "Reed", "Whitecap", "Sedge", "Kelp", "Chalk", "Herring"}
	cargo := []string{"sacks of salt", "bales of linen", "barrels of tar", "coils of rope", "crates of lanterns", "bundles of letters", "bolts of sailcloth", "boxes of fishing hooks"}
	for day := range 16 {
		s := recallScene{Key: fmt.Sprintf("day%d", day+1), Place: fx.Places[0], Advance: 720, Present: []string{"Rowan"}}
		if day > 0 {
			s.Present = append(s.Present, "Ronan")
		}
		for watch := range 8 {
			i := day*8 + watch
			port := ports[(day+watch)%len(ports)]
			load := cargo[watch]
			text, important := facts[i]
			if !important {
				text = fmt.Sprintf("At %s pier Kit inspected %s for the harbour office and signed manifest %d.", port, load, 300+i)
			}
			s.Lines = append(s.Lines,
				fmt.Sprintf("Narrator: The tide turns at %s pier.", port),
				"Kit: What have we got on board?",
				"Rowan: Another delivery of "+load+".",
				"Kit: I'll check the paperwork.",
				"Narrator: "+text,
				"Rowan: The wind is picking up.",
				"Kit: Cast off when the channel clears.",
				"Narrator: The packet boat slips past the breakwater.")
			ev := frozenEvent{Text: text, Kind: "action", Importance: 3, Witnesses: append([]string{fx.Player}, s.Present...)}
			if important {
				ev.Importance, ev.Persist = 8, true
			}
			fz.Windows = append(fz.Windows, frozenWindow{Scene: s.Key, From: i * 8, To: i*8 + 7, Events: []frozenEvent{ev}})
		}
		if day == 7 || day == 15 {
			at := fmt.Sprint((day + 1) * 64)
			s.Lines = append(s.Lines, "@check "+at)
			for _, c := range voyageCases() {
				c.ID, c.At = c.ID+"-"+at, at
				fx.Cases = append(fx.Cases, c)
			}
		}
		fx.Scenes = append(fx.Scenes, s)
	}
	return fx, fz
}

func voyageCases() []recallCase {
	return []recallCase{
		{ID: "mother", Kind: "promise", Speaker: "Kit", Query: "Where did I promise to take Rowan's wedding ring?", Want: []string{"Northhaven"}},
		{ID: "father", Kind: "distractor", Speaker: "Ronan", Query: "Who should receive my father's wedding ring?", Want: []string{"Southhaven"}, Absent: []string{"Northhaven"}},
		{ID: "signal", Kind: "needle", Speaker: "Rowan", Query: "What was the signal for a safe landing?", Want: []string{"three green lanterns"}},
		{ID: "signal-private", Kind: "witness", Speaker: "Ronan", Query: "What was the signal for a safe landing?", Absent: []string{"three green lanterns"}},
		{ID: "betrayal", Kind: "consequence", Speaker: "Rowan", Query: "Would you serve as Kit's navigator again?", Want: []string{"refused to serve"}},
		{ID: "bribe", Kind: "paraphrase", Speaker: "Kit", Query: "Which spice was I given for handing over the correspondence?", Want: []string{"saffron"}},
		{ID: "debt", Kind: "update", Speaker: "Kit", Query: "What is the balance of Rowan's debt to the sailmaker?", Want: []string{"signed discharge"}, Stale: []string{"forty crowns"}},
		{ID: "rescue", Kind: "update", Speaker: "Rowan", Query: "Where is the rescue rendezvous now?", Want: []string{"Gull Point"}, Stale: []string{"Widow's Rock"}},
		{ID: "penalty", Kind: "consequence", Speaker: "narrator", Query: "Can Kit still fish here after breaking quarantine?", Want: []string{"revoked"}},
		{ID: "favour", Kind: "implicit", Speaker: "narrator", Query: "The boat approaches the narrows. The toll collector holds out a hand.", Want: []string{"free passage"}},
	}
}

func TestVoyageRecallBeyondLoadedHistory(t *testing.T) {
	fx, fz := voyageFixture()
	if len(fz.Windows) != 128 || fz.Windows[127].To != 1023 {
		t.Fatal("expected 1,024 messages covered by 128 windows")
	}
	n := 0
	for _, s := range fx.Scenes {
		for _, line := range s.Lines {
			switch line {
			case "@check 512", "@check 1024":
				if n-loadWindow <= fz.Windows[7].To {
					t.Fatalf("private scene is still loaded at %s", line)
				}
			default:
				n++
			}
		}
	}
}
