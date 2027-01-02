package prompt

import (
	"os"
	"strconv"
	"testing"

	"ipg/internal/llm"
)

// TestLiveArcWantEnd asks the real model whether a scene ends a goal. Promises and unrelated
// scenes must never end one; an achieved or lost goal must end the right way in most runs.
//
//	IPG_LLM_URL=http://localhost:5001 go test ./internal/prompt -run LiveArcWantEnd -v
func TestLiveArcWantEnd(t *testing.T) {
	url := os.Getenv("IPG_LLM_URL")
	if url == "" {
		t.Skip("IPG_LLM_URL not set")
	}
	client, err := llm.New(llm.Config{BaseURL: url, APIKey: os.Getenv("IPG_LLM_KEY"), ChatModel: os.Getenv("IPG_LLM_MODEL")})
	if err != nil {
		t.Fatal(err)
	}
	runs := 3
	if n, err := strconv.Atoi(os.Getenv("IPG_ARC_RUNS")); err == nil && n > 0 {
		runs = n
	}
	en, es := "to find her missing brother", "encontrar a su hermano desaparecido"
	for _, c := range []struct {
		name, want, how string
		events          []string
	}{
		{"achieved en", en, WantAchieved, []string{"Aria led Mira to the old mill.", "Mira found her missing brother Tomas alive in the cellar.", "Mira and Tomas walked home together."}},
		{"lost en", en, WantLost, []string{"Aria led Mira to the old mill.", "Mira found the body of her missing brother Tomas.", "Mira buried Tomas beside the river."}},
		{"shop lost en", "to keep her father's shop open", WantLost, []string{"A fire broke out in Mira's shop at night.", "The shop burned to the ground with everything in it.", "Mira sold the empty lot to Aria."}},
		{"promise en", en, "", []string{"Mira told Aria about her missing brother.", "Aria promised Mira to help find him.", "Mira and Aria planned to search the mill tomorrow."}},
		{"clue en", en, "", []string{"Aria and Mira searched the old mill.", "Mira found her brother's scarf in the empty cellar.", "Mira and Aria left without finding him."}},
		{"unrelated en", en, "", []string{"A thief grabbed the day's takings from Mira's shop.", "Aria caught the thief and returned the money to Mira.", "Mira thanked Aria and closed the shop."}},
		{"achieved es", es, WantAchieved, []string{"Aria llevó a Mira al viejo molino.", "Mira encontró vivo en el sótano a su hermano desaparecido, Tomás.", "Mira y Tomás volvieron juntos a casa."}},
		{"lost es", es, WantLost, []string{"Aria llevó a Mira al viejo molino.", "Mira encontró el cadáver de su hermano desaparecido, Tomás.", "Mira enterró a Tomás junto al río."}},
		{"promise es", es, "", []string{"Mira le habló a Aria de su hermano desaparecido.", "Aria le prometió a Mira ayudarla a encontrarlo.", "Mira y Aria planearon registrar el molino al día siguiente."}},
		{"clue es", es, "", []string{"Aria y Mira registraron el viejo molino.", "Mira encontró la bufanda de su hermano en el sótano vacío.", "Mira y Aria se fueron sin encontrarlo."}},
		{"unrelated es", es, "", []string{"Un ladrón robó la caja de la tienda de Mira.", "Aria atrapó al ladrón y devolvió el dinero a Mira.", "Mira le dio las gracias a Aria y cerró la tienda."}},
	} {
		t.Run(c.name, func(t *testing.T) {
			in := ArcInput{PlayerName: "Aria", Opinions: true, Tags: true, Wants: true, KnownPeople: []string{"Mira"},
				People: []ArcPerson{{Name: "Mira", Core: "A practical shopkeeper.", Saw: []int{0, 1, 2}, Want: c.want}}}
			for _, e := range c.events {
				in.Events = append(in.Events, ArcEvent{Text: e, Importance: 7, Characters: []string{"Mira", "Aria"}})
			}
			right, wrong := 0, 0
			for i := range runs {
				msgs, grammar := BuildArc(in)
				temp := 0.4
				res, err := client.Chat(t.Context(), llm.ChatRequest{Messages: msgs, MaxTokens: ArcMaxTokens(in),
					Samplers: llm.Samplers{Temperature: &temp}, Grammar: grammar})
				if err != nil {
					t.Fatal(err)
				}
				how, next := "", ""
				if out := ParseArc(res.Text, in); len(out.People) > 0 {
					if e := out.People[0].WantEnd; e != nil {
						how = e.How
						next = " | " + e.Text
					}
					if w := out.People[0].Want; w != nil {
						next += " | next: " + w.Text
					}
				}
				t.Logf("run %d: %q%s", i+1, how, next)
				if how != c.how {
					t.Log(compactJSON(res.Text))
				}
				switch how {
				case c.how:
					right++
				case "":
				default:
					wrong++
				}
			}
			t.Logf("right %d/%d, wrong ending %d", right, runs, wrong)
			if wrong > 0 || right*2 < runs {
				t.Errorf("right %d/%d, wrong ending %d", right, runs, wrong)
			}
		})
	}
}
