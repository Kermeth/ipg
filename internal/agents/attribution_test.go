package agents

import "testing"

// The detector behind the card live test, pinned against real model output from three
// recorded runs. A quoted line proves nothing on its own — an NPC speaking is good narration —
// so the only thing worth failing a build over is an attribution that reads one way.
func TestAttributedToPlayer(t *testing.T) {
	cases := []struct {
		name string
		text string
		want bool
	}{{
		name: "unattributed quote after the player acts",
		// The failure that produced silenceRule. Read by a person it is plainly Trancos
		// speaking, but there is no verb and no subject, so no string check can prove it.
		text: `*He shoves past the damp shoulders of travelers.* "Out of the way." *His fingers grip the counter.*`,
		want: false,
	}, {
		name: "named attribution to the player",
		text: `*He leans across the table.* "You have been following me," says Trancos, his hand on the bow.`,
		want: true,
	}, {
		name: "named attribution, verb first",
		text: `"I have nothing left to lose," mutters Trancos.`,
		want: true,
	}, {
		name: "player named then a speech verb close by",
		text: `Trancos, exhausted, replies that the debt is not his.`,
		want: true,
	}, {
		// Every quote in the run after the fix. All of them other people, all of them wanted.
		name: "npc speaks in a crowded room",
		text: `*A stout man in a stained apron looks up from a keg and shouts over the din.* "Watch where you're going, stranger!"`,
		want: false,
	}, {
		name: "npc speaks, invented on the spot",
		text: `*The smell of damp earth hangs in the air.* "The woods are watching tonight," *whispers a voice from the darkness.*`,
		want: false,
	}, {
		name: "npc named beside the player",
		text: `*Trancos sets down the coin.* "Empty pockets don't pay for steel," says Torvin, wiping his hands.`,
		want: false,
	}, {
		name: "the player is merely mentioned",
		text: `*One grizzled man by the fire narrows his eyes as Trancos passes, tracking his movement.*`,
		want: false,
	}, {
		name: "no speech at all",
		text: `*Cold rain lashes against his skin and soaks through his worn leather armor.*`,
		want: false,
	}}

	for _, c := range cases {
		if got := attributedToPlayer(c.text, "Trancos"); got != c.want {
			t.Errorf("%s: attributedToPlayer = %v, want %v\n  %s", c.name, got, c.want, c.text)
		}
	}
}
