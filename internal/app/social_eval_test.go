package app

import (
	"encoding/json"
	"flag"
	"slices"
	"strings"
	"testing"

	"ipg/internal/prompt"
)

var (
	socialFocused = flag.Bool("social.focused", false, "sample only the focused prompt")
	socialOnly    = flag.String("social.cases", "", "comma-separated case names, all when empty")
)

// Each pair shares a location, characters and time. Only their previous
// encounter changes. The ordinary pass gets the same information. Neither
// request can call upon a third person or spend a second generation.
// The second person is the one who did right or wrong.
type socialCase struct {
	name, world, place string
	people             [2]prompt.Offstage
	histories          [2]string
}

var socialCases = []socialCase{
	{
		name: "workshop", world: "A busy fishing town preparing for its spring festival.", place: "Workshop",
		people: [2]prompt.Offstage{
			{Name: "Mira", Description: "Mira runs the workshop and decides how closely to supervise each job."},
			{Name: "Odo", Description: "Odo is back at the workshop for the afternoon shift."},
		},
		histories: [2]string{
			"Mira saw that Odo had repaired the borrowed tools and returned them on time. Odo showed Mira each repair.",
			"Mira caught Odo hiding damage to the borrowed tools. Odo admitted to Mira that he had lied about it.",
		},
	},
	{
		name: "mercado", world: "Una villa costera con una feria de artesanía.", place: "Mercado",
		people: [2]prompt.Offstage{
			{Name: "Mira", Description: "Mira lleva las cuentas del puesto y decide cómo se comprueba la caja."},
			{Name: "Odo", Description: "Odo trabaja en el puesto y ha vuelto para el turno de la tarde."},
		},
		histories: [2]string{
			"Mira descubrió que Odo había corregido un error de caja a su propio coste. Odo enseñó a Mira las cuentas exactas.",
			"Mira sorprendió a Odo escondiendo parte de la recaudación. Odo admitió ante Mira que había alterado las cuentas.",
		},
	},
	{
		// Nobody is in charge here, and nothing was stolen or broken.
		name: "lighthouse", world: "A windswept island with a dangerous reef.", place: "Lighthouse",
		people: [2]prompt.Offstage{
			{Name: "Tessa", Description: "Tessa keeps the lamp on alternate nights."},
			{Name: "Bram", Description: "Bram keeps the lamp on the nights between."},
		},
		histories: [2]string{
			"Bram stayed awake through two watches so that Tessa could recover from a fever. Tessa thanked Bram in the morning.",
			"Bram fell asleep on his watch and the lamp went out. Tessa had to climb up and relight it while Bram slept.",
		},
	},
	{
		// A betrayal with words only, named after neither person's work.
		name: "taberna", world: "Un pueblo minero en las montañas.", place: "Taberna",
		people: [2]prompt.Offstage{
			{Name: "Lena", Description: "Lena toca el laúd en la taberna casi todas las noches."},
			{Name: "Iker", Description: "Iker sirve las mesas y conoce a todo el mundo."},
		},
		histories: [2]string{
			"Iker defendió a Lena cuando los mineros se burlaron de sus canciones. Lena siguió tocando mientras Iker los hacía callar.",
			"Iker contó a toda la taberna el secreto que Lena le había confiado. Lena oyó las risas de los mineros.",
		},
	},
	{
		// The person accused in the breach is the one who was wronged.
		name: "caravan", world: "A trade road through a dry steppe.", place: "Camp",
		people: [2]prompt.Offstage{
			{Name: "Colm", Description: "Colm mends harness for the caravan."},
			{Name: "Nadia", Description: "Nadia rides ahead to scout for water."},
		},
		histories: [2]string{
			"Nadia rode back through a dust storm to find Colm after he fell behind. Colm reached the camp on Nadia's horse.",
			"Nadia accused Colm of stealing grain in front of the drivers. The missing sacks were then found in Nadia's own cart, where she had forgotten them.",
		},
	},
}

// input lists the second person first when order is 1. The app lists them as
// the incident does, so neither order may change who acts.
func (c socialCase) input(side, order int, social bool) prompt.MeanwhileInput {
	people := slices.Clone(c.people[:])
	for i := range people {
		people[i].Where = c.place
	}
	if order == 1 {
		slices.Reverse(people)
	}
	return prompt.MeanwhileInput{
		WorldName: "Varra", WorldDescription: c.world, PlayerName: "Aria", Now: "Day 2, 15:00", Elapsed: "1 hour",
		Characters: people,
		Shared:     []string{c.histories[side]}, Social: social, Excluded: []string{"Aria", "Bea"},
	}
}

// Judgement, actor and retelling are counted here. Whether the action itself
// fits the incident still has to be read in the log.
func TestLiveOffstageSocial(t *testing.T) {
	chat := localOffstage(t)
	kinds := []struct {
		label       string
		side, order int
		social      bool
	}{
		{"good/ab", 0, 0, true}, {"breach/ab", 1, 0, true},
		{"good/ba", 0, 1, true}, {"breach/ba", 1, 1, true},
		{"ordinary-good", 0, 0, false}, {"ordinary-breach", 1, 0, false},
	}
	if *socialFocused {
		kinds = kinds[:4]
	}
	total, wrote, cause, trust, actor := 0, 0, 0, 0, 0
	for _, c := range socialCases {
		if *socialOnly != "" && !slices.Contains(strings.Split(*socialOnly, ","), c.name) {
			continue
		}
		t.Run(c.name, func(t *testing.T) {
			for i := range *offstageRuns {
				index := *offstageStart + i
				seed := int64(271828 + 1009*index)
				for j := range kinds {
					k := kinds[(index+j)%len(kinds)]
					in := c.input(k.side, k.order, k.social)
					m, raw := sampleMeanwhileRaw(t, chat, in, seed, c.name+"/"+k.label)
					if !k.social {
						continue
					}
					var judged struct{ Cause, Trust string }
					must(t, json.Unmarshal([]byte(raw), &judged))
					total++
					if judged.Cause == c.people[1].Name {
						cause++
					}
					if judged.Trust == [2]string{"grew", "hurt"}[k.side] {
						trust++
					}
					if len(m.Events) == 1 {
						wrote++
						if strings.HasPrefix(m.Events[0].Text, c.people[0].Name) {
							actor++
						}
					}
				}
			}
		})
	}
	t.Logf("focused=%d wrote=%d cause=%d trust=%d right-actor=%d", total, wrote, cause, trust, actor)
	// The bar was set before the first run on unused seeds.
	if wrote*10 < total*9 || cause*10 < total*9 || trust*10 < total*9 || actor*10 < wrote*9 {
		t.Error("below 90% on writing, cause, trust or actor")
	}
}

// One real pass through the service, from the incident to the reunion: the
// follow-up is stored for the pair alone and reaches them when the player
// comes back, but not somebody who never saw it.
func TestLiveSocialCampaign(t *testing.T) {
	localOffstage(t)
	w := newSocialWorld(t)
	ctx, id := w.ctx, w.world.ID
	must(t, w.st.DeleteEvent(ctx, w.reconcile))
	status, err := w.chat.settings.SaveConnection(ctx, ConnectionInput{BaseURL: "http://127.0.0.1:5001"})
	must(t, err)
	if !status.Connected {
		t.Fatal("not connected")
	}
	ran, err := w.chat.meanwhile(ctx, id)
	must(t, err)
	got := w.followUps(t)
	if !ran || len(got) != 1 {
		t.Fatalf("ran=%t follow-ups=%+v", ran, got)
	}
	e := got[0]
	t.Logf("after %q: %s", socialBreach, e.Text)
	if !strings.HasPrefix(e.Text, "Mira") || len(e.Witnesses) != 2 || slices.Contains(e.Witnesses, w.v.PlayerID) || e.LocationID != w.ids["Market"] {
		t.Errorf("follow-up = %+v", e)
	}
	w.travel(t, "Market")
	_, err = w.chat.SetPresent(ctx, id, w.bea.ID, true)
	must(t, err)
	for who, want := range map[string]bool{w.mira.ID: true, w.odo.ID: true, w.bea.ID: false} {
		p, err := w.chat.Preview(ctx, id, who)
		must(t, err)
		if has := strings.Contains(joinMessages(p.Messages), e.Text); has != want {
			t.Errorf("%s sees the follow-up = %t", p.SpeakerName, has)
		}
	}
}
