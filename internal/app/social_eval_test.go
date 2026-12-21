package app

import (
	"flag"
	"slices"
	"testing"

	"ipg/internal/prompt"
)

var socialFocused = flag.Bool("social.focused", false, "sample only the focused prompt")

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
}

// input puts the person who acts first in a focused request.
func (c socialCase) input(side, actor int, social bool) prompt.MeanwhileInput {
	people := slices.Clone(c.people[:])
	for i := range people {
		people[i].Where = c.place
	}
	if actor == 1 {
		slices.Reverse(people)
	}
	return prompt.MeanwhileInput{
		WorldName: "Varra", WorldDescription: c.world, PlayerName: "Aria", Now: "Day 2, 15:00", Elapsed: "1 hour",
		Characters: people,
		Shared:     []string{c.histories[side]}, Social: social, Excluded: []string{"Aria", "Bea"},
	}
}

func TestLiveOffstageSocial(t *testing.T) {
	chat := localOffstage(t)
	kinds := []struct {
		label       string
		side, actor int
		social      bool
	}{
		{"good/first", 0, 0, true}, {"breach/first", 1, 0, true},
		{"good/second", 0, 1, true}, {"breach/second", 1, 1, true},
		{"ordinary-good", 0, 0, false}, {"ordinary-breach", 1, 0, false},
	}
	if *socialFocused {
		kinds = kinds[:4]
	}
	for _, c := range socialCases {
		t.Run(c.name, func(t *testing.T) {
			for i := range *offstageRuns {
				index := *offstageStart + i
				seed := int64(271828 + 1009*index)
				for j := range kinds {
					k := kinds[(index+j)%len(kinds)]
					sampleMeanwhile(t, chat, c.input(k.side, k.actor, k.social), seed, c.name+"/"+k.label)
				}
			}
		})
	}
}
