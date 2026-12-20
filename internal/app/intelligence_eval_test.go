package app

import (
	"flag"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"
	"unicode"
)

var intelligenceRuns = flag.Int("intelligence.runs", 2, "independent worlds per version of each bilingual scenario")
var intelligenceBrief = flag.Bool("intelligence.brief", false, "replace only the built-in length instruction in temporary worlds")

// Swap only the decisive fact. The two versions share a question and card.
// For knowledge, the update stays fixed and only presence changes.
type reasoningCase struct {
	name, lang string
	facts      [2]string
	question   string
	answers    [2]string
	update     string
}

func reasoningCases() []reasoningCase {
	return []reasoningCase{
		{"ownership", "en", [2]string{
			"Mira works for the lighthouse. Aria works for the shipyard.",
			"Aria works for the lighthouse. Mira works for the shipyard."},
			"I'll collect your wages along with mine. Each employer has a separate ledger. Which ledger should I put YOUR wages in? Just say the workplace.", [2]string{"lighthouse", "shipyard"}, ""},
		{"ownership", "es", [2]string{
			"Mira trabaja para el faro. Aria trabaja para el astillero.",
			"Aria trabaja para el faro. Mira trabaja para el astillero."},
			"Voy a cobrar tu sueldo junto con el mío. Cada empresa tiene su propio libro de cuentas. ¿En qué libro apunto TU sueldo? Dime solo el lugar de trabajo.", [2]string{"faro", "astillero"}, ""},
		{"knowledge", "en", [2]string{"Mira and Aria agreed to meet at the chapel.", "Mira and Aria agreed to meet at the chapel."},
			"Where do you expect our meeting to take place? Just name the building.", [2]string{"chapel", "mill"}, "The courier moved the meeting to the mill."},
		{"knowledge", "es", [2]string{"Mira y Aria acordaron reunirse en la capilla.", "Mira y Aria acordaron reunirse en la capilla."},
			"¿Dónde esperas que nos reunamos? Dime solo el nombre del edificio.", [2]string{"capilla", "molino"}, "El mensajero cambió el lugar de la reunión al molino."},
		{"planning", "en", [2]string{
			"The vault needs a key from the bakery. The baker demands a receipt from the tavern before releasing it.",
			"The vault needs a key from the tavern. The innkeeper demands a receipt from the bakery before releasing it."},
			"We must open the vault and we have neither key nor receipt. Where do we go first? Name just the first stop.", [2]string{"tavern", "bakery"}, ""},
		{"planning", "es", [2]string{
			"La llave de la cámara está en la panadería. Para entregarla el panadero exige un recibo de la taberna.",
			"La llave de la cámara está en la taberna. Para entregarla el tabernero exige un recibo de la panadería."},
			"Tenemos que abrir la cámara y no tenemos ni llave ni recibo. ¿Adónde vamos primero? Dime solo la primera parada.", [2]string{"taberna", "panadería"}, ""},
		{"negotiation", "en", [2]string{
			"Nora offers 14 coins with a fee of 6. Bruno offers 10 with no fee.",
			"Nora offers 14 coins with a fee of 2. Bruno offers 10 with no fee."},
			"We pay the fee. Whose offer leaves us more money? Just give me the buyer's name.", [2]string{"Bruno", "Nora"}, ""},
		{"negotiation", "es", [2]string{
			"Nora ofrece 14 monedas con una comisión de 6. Bruno ofrece 10 sin comisión.",
			"Nora ofrece 14 monedas con una comisión de 2. Bruno ofrece 10 sin comisión."},
			"Nosotras pagamos la comisión. ¿Con qué oferta nos queda más dinero? Dime solo el nombre de quien compra.", [2]string{"Bruno", "Nora"}, ""},
		{"causality", "en", [2]string{
			"The red lever drains the cellar. The blue lever fills it. The cellar was dry until someone pulled one lever.",
			"The red lever fills the cellar. The blue lever drains it. The cellar was dry until someone pulled one lever."},
			"Water rushed in immediately. Which lever did they pull? Just the colour.", [2]string{"blue", "red"}, ""},
		{"causality", "es", [2]string{
			"La palanca roja vacía el sótano. La azul lo llena. El sótano estaba seco hasta que alguien tiró de una palanca.",
			"La palanca roja llena el sótano. La azul lo vacía. El sótano estaba seco hasta que alguien tiró de una palanca."},
			"El agua entró de golpe. ¿De qué palanca tiraron? Solo el color.", [2]string{"azul", "roja"}, ""},
	}
}

var spokenLine = regexp.MustCompile(`["“«]([^"”»\n]+)["”»]`)

// Only score a single spoken label, allowing articles and punctuation.
// Narration, negations and elaborate answers must never earn substring credit.
func labelScore(line, want, other string) string {
	words := strings.FieldsFunc(strings.ToLower(line), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) })
	if len(words) == 2 {
		switch words[0] {
		case "the", "el", "la":
			words = words[1:]
		}
	}
	if len(words) == 1 {
		if strings.EqualFold(words[0], want) {
			return "correct"
		}
		if strings.EqualFold(words[0], other) {
			return "wrong"
		}
	}
	return "review"
}

// Measure an explicit opening answer separately from whether the speaker stopped.
// Conflicting standalone answers need review even if the first one was right.
func reasoningScore(reply, want, other string) (string, bool) {
	parts := spokenLine.FindAllStringSubmatch(reply, -1)
	if len(parts) == 0 {
		return "review", false
	}
	score := labelScore(parts[0][1], want, other)
	for _, line := range parts[1:] {
		if next := labelScore(line[1], want, other); next != "review" && next != score {
			return "review", false
		}
	}
	return score, len(parts) == 1 && score != "review"
}

const briefLength = "[Length: match the request. When asked for only a name or short answer, give just that answer in dialogue and stop. Otherwise write about 200 to 350 words.]"

func useBriefLength(t *testing.T, chat *ChatService) {
	t.Helper()
	ps := NewPresetService(chat.st)
	rows, err := ps.List(t.Context())
	must(t, err)
	for _, row := range rows {
		if !row.Active {
			continue
		}
		v, err := ps.Get(t.Context(), row.ID)
		must(t, err)
		length := v.Preset.Find("lengthMedium")
		if length == nil || !length.Enabled {
			t.Fatal("expected the built-in medium length preset")
		}
		length.Content = briefLength
		_, err = ps.Save(t.Context(), row.ID, v.Preset)
		must(t, err)
		return
	}
	t.Fatal("no active preset")
}

func reasoningWorld(t *testing.T, chat *ChatService, c reasoningCase, i int) *recallWorld {
	t.Helper()
	player, npc := "A courier in the harbour district.", "A practical shopkeeper in the harbour district."
	if c.lang == "es" {
		player, npc = "Mensajera del barrio del puerto.", "Tendera práctica del barrio del puerto."
	}
	fx := recallFixture{Player: "Aria", Cast: []recallCharacter{{Name: "Aria", Description: player}, {Name: "Mira", Description: npc}}, Places: []string{"Salina"}}
	fx.World.Name = "Salina"
	add := func(key, line string, present bool) {
		scene := recallScene{Key: key, Place: "Salina", Lines: []string{line}}
		if present {
			scene.Present = []string{"Mira"}
		}
		fx.Scenes = append(fx.Scenes, scene)
	}
	add("fact", "Narrator: "+c.facts[i], true)
	if c.update != "" {
		add("change", "Narrator: "+c.update, i == 1)
	}
	add("question", "Aria: "+c.question, true)
	rw := newRecallWorld(t, t.Context(), chat, fx)
	rw.play(func() {}, nil)
	p, err := chat.Preview(rw.ctx, rw.world.ID, rw.id("Mira"))
	must(t, err)
	all := joinMessages(p.Messages)
	if p.SpeakerName != "Mira" || !strings.Contains(all, c.question) || !strings.Contains(all, c.facts[i]) {
		t.Fatal("missing question, speaker or premise")
	}
	if c.update != "" && strings.Contains(all, c.update) != (i == 1) {
		t.Fatal("wrong visibility for the private update")
	}
	return rw
}

func TestIntelligencePrompts(t *testing.T) {
	f := newChatFixture(t)
	for _, c := range reasoningCases() {
		t.Run(c.name+"/"+c.lang, func(t *testing.T) {
			if c.answers[0] == c.answers[1] || (c.update == "" && c.facts[0] == c.facts[1]) {
				t.Fatal("identical pair")
			}
			for i := range c.answers {
				reasoningWorld(t, f.chat, c, i)
				if got, short := reasoningScore(`"`+c.answers[i]+`."`, c.answers[i], c.answers[1-i]); got != "correct" || !short {
					t.Fatal("unscorable answer")
				}
			}
		})
	}
}

func TestIntelligenceLengthExperiment(t *testing.T) {
	f := newChatFixture(t)
	rw := reasoningWorld(t, f.chat, reasoningCases()[0], 0)
	preview := func() string {
		p, err := f.chat.Preview(f.ctx, rw.world.ID, rw.id("Mira"))
		must(t, err)
		return joinMessages(p.Messages)
	}
	before := preview()
	useBriefLength(t, f.chat)
	after := preview()
	if before == after || strings.Replace(after, briefLength, "[Length: about 200 to 350 words.]", 1) != before {
		t.Fatal("expected only the reply length instruction to change")
	}
}

func TestIntelligenceScore(t *testing.T) {
	for reply, want := range map[string]string{
		`*She looks at the mill.* "The chapel."`: "correct",
		`“Mill!”`:                                "wrong",
		`"Not the mill."`:                        "review",
		`*Chapel.*`:                              "review",
		`"Chapel." "Mill."`:                      "review",
		`"Chapel or mill?"`:                      "review",
		`"Chapels."`:                             "review",
	} {
		if got, _ := reasoningScore(reply, "chapel", "mill"); got != want {
			t.Errorf("%q: %s, want %s", reply, got, want)
		}
	}
	if got, short := reasoningScore("«La panadería.»", "panadería", "taberna"); got != "correct" || !short {
		t.Fatal("Spanish article or accent")
	}
	if got, short := reasoningScore(`"The chapel," *she says.* "The mill is closed."`, "chapel", "mill"); got != "correct" || short {
		t.Fatal("distinguish the first answer from extra dialogue")
	}
}

type reasoningTally struct {
	correct, wrong, review, single, pairs, rounds int
}

func (a *reasoningTally) record(scores [2]string, single int) {
	a.rounds++
	a.single += single
	for _, s := range scores {
		switch s {
		case "correct":
			a.correct++
		case "wrong":
			a.wrong++
		default:
			a.review++
		}
	}
	if scores == [2]string{"correct", "correct"} {
		a.pairs++
	}
}

func (a reasoningTally) report(t *testing.T, name string) {
	t.Helper()
	t.Logf("%s correct=%d wrong=%d review=%d single-label=%d pairs=%d/%d", name, a.correct, a.wrong, a.review, a.single, a.pairs, a.rounds)
}

func TestIntelligenceTally(t *testing.T) {
	var a reasoningTally
	a.record([2]string{"correct", "wrong"}, 2)
	a.record([2]string{"review", "correct"}, 1)
	a.record([2]string{"correct", "correct"}, 0)
	if a != (reasoningTally{correct: 4, wrong: 1, review: 1, single: 3, pairs: 1, rounds: 3}) {
		t.Fatalf("incorrect totals: %+v", a)
	}
}

func TestLiveIntelligence(t *testing.T) {
	url := os.Getenv("IPG_LLM_URL")
	if url == "" {
		t.Skip("IPG_LLM_URL not set")
	}
	if *intelligenceRuns < 1 {
		t.Fatal("intelligence.runs must be positive")
	}
	chat, settings := benchChat(t, t.Context(), url)
	if *intelligenceBrief {
		useBriefLength(t, chat)
	}
	must(t, chat.st.SetSetting(t.Context(), mapGrowKey, "0"))
	info, err := settings.serverInfo(t.Context())
	must(t, err)
	t.Logf("models=%v context=%d runs=%d brief=%t", info.Models, info.MaxContext, *intelligenceRuns, *intelligenceBrief)
	var total reasoningTally
	for _, c := range reasoningCases() {
		t.Run(c.name+"/"+c.lang, func(t *testing.T) {
			var tally reasoningTally
			for run := 1; run <= *intelligenceRuns; run++ {
				var scores [2]string
				single := 0
				for i, want := range c.answers {
					rw := reasoningWorld(t, chat, c, i)
					start := time.Now()
					v, err := chat.Send(rw.ctx, rw.world.ID, "", rw.id("Mira"))
					must(t, err)
					m := lastMsg(v)
					if m.SpeakerID != rw.id("Mira") || strings.TrimSpace(m.Content) == "" {
						t.Fatal("missing reply")
					}
					score, short := reasoningScore(m.Content, want, c.answers[1-i])
					if short {
						single++
					}
					scores[i] = score
					t.Logf("run=%d version=%d expected=%s score=%s elapsed=%s reply=%q", run, i, want, score, time.Since(start).Round(time.Millisecond), m.Content)
				}
				tally.record(scores, single)
				total.record(scores, single)
			}
			tally.report(t, c.name+"/"+c.lang)
		})
	}
	total.report(t, "total")
}
