package app

import (
	"testing"

	"ipg/internal/prompt"
)

// Each pair shares a location, characters and time. Only their previous
// encounter changes. The ordinary pass gets the same information. Neither
// request can call upon a third person or spend a second generation.
type socialCase struct {
	name, world, place, first, second string
	histories                         [2]string
}

var socialCases = []socialCase{
	{
		name: "workshop", world: "A busy fishing town preparing for its spring festival.", place: "Workshop",
		first:  "Mira runs the workshop and decides how closely to supervise each job.",
		second: "Odo is back at the workshop for the afternoon shift.",
		histories: [2]string{
			"Mira saw that Odo had repaired the borrowed tools and returned them on time. Odo showed Mira each repair.",
			"Mira caught Odo hiding damage to the borrowed tools. Odo admitted to Mira that he had lied about it.",
		},
	},
	{
		name: "mercado", world: "Una villa costera con una feria de artesanía.", place: "Mercado",
		first:  "Mira lleva las cuentas del puesto y decide cómo se comprueba la caja.",
		second: "Odo trabaja en el puesto y ha vuelto para el turno de la tarde.",
		histories: [2]string{
			"Mira descubrió que Odo había corregido un error de caja a su propio coste. Odo enseñó a Mira las cuentas exactas.",
			"Mira sorprendió a Odo escondiendo parte de la recaudación. Odo admitió ante Mira que había alterado las cuentas.",
		},
	},
}

func (c socialCase) input(side int, social bool) prompt.MeanwhileInput {
	return prompt.MeanwhileInput{
		WorldName: "Varra", WorldDescription: c.world, PlayerName: "Aria", Now: "Day 2, 15:00", Elapsed: "1 hour",
		Characters: []prompt.Offstage{
			{Name: "Mira", Where: c.place, Description: c.first},
			{Name: "Odo", Where: c.place, Description: c.second},
		},
		Shared: []string{c.histories[side]}, Social: social, Excluded: []string{"Aria", "Bea"},
	}
}

func TestLiveOffstageSocial(t *testing.T) {
	chat := localOffstage(t)
	for _, c := range socialCases {
		for i := range *offstageRuns {
			index := *offstageStart + i
			seed := int64(271828 + 1009*index)
			for j := range 4 {
				k := (index + j) % 4
				label := c.name + "/" + []string{"good", "breach", "ordinary-good", "ordinary-breach"}[k]
				sampleMeanwhile(t, chat, c.input(k%2, k < 2), seed, label)
			}
		}
	}
}
