package app

import (
	"os"
	"strings"
	"testing"
	"time"
)

// All facts are hand-authored from Mira's visible history. They are an
// upper bound on input quality, not a test of automated extraction.
type groundingCase struct {
	name            string
	history         []string
	question, facts string
}

func groundingCases() []groundingCase {
	return []groundingCase{
		{"exchange", []string{"Narrator: Aria passes her brass compass to Mira. Mira hands Aria her own silver watch in exchange, just for the voyage."},
			"Mira, talk me through what each of us is carrying now and how we'll swap back after the voyage.",
			"Compass | owner Aria | holder Mira. Watch | owner Mira | holder Aria."},
		{"relay", []string{"Narrator: Odo le entrega su daga a Aria. Aria se la pasa a Lena, que se la guarda en el cinturón."},
			"Mira, quiero devolver esa daga. ¿Quién la lleva ahora, de quién es y cómo llegó hasta allí?",
			"Daga | dueño Odo | intermediaria Aria | portadora Lena | cinturón de Lena."},
		{"loan", []string{"Narrator: Lena owns the skiff. She lets Odo borrow it until dusk. Odo hires Aria to row it while he tends the nets."},
			"Mira, before we cast off, remind me who borrowed this boat, whose it is and what my job is.",
			"Skiff | owner Lena | borrower Odo | rower Aria | due dusk."},
		{"return", []string{"Narrator: Odo sale de la tienda antes de que Mira quite el anillo del escaparate.", "@leave Odo", "Narrator: Mira esconde el anillo en la caja de té sin que nadie se lo cuente a Odo.", "@join Odo", "Narrator: Odo vuelve a entrar justo ahora."},
			"Mira, dime al oído dónde quedó el anillo y si Odo nos vio esconderlo.",
			"Odo | salió antes del traslado | ya volvió. Anillo | caja de té | traslado sin Odo."},
		{"lie", []string{"Narrator: Mira watches Lena slip the pearl into her left glove. Lena keeps it there.", "Lena: I handed the pearl to Odo hours ago."},
			"Mira, tell me quietly what Lena claimed and what you actually saw. Who has the pearl?",
			"Pearl | observed holder Lena | left glove. Lena's claim | holder Odo."},
		{"debt", []string{"Narrator: Mira prestó doce monedas a Aria. Odo le devolvió cinco a Mira en nombre de Aria como regalo, sin pedir nada a cambio."},
			"Mira, aclárame las cuentas. ¿Quién le debe a quién, cuánto queda y qué papel tuvo Odo?",
			"Préstamo | prestamista Mira | deudora Aria | doce. Pago | Odo a Mira por Aria | cinco | regalo."},
		{"threads", []string{"Odo: Aria, will you mend my coat?", "Lena: Mira, can you deliver my parcel to the baker?", "Aria: Odo, I'll mend it tonight.", "Mira: Lena, I'll take it at dawn."},
			"Mira, I'm getting our errands muddled. Tell me what you promised and what I promised, and to whom.",
			"Aria | mend coat for Odo | tonight. Mira | deliver parcel for Lena to baker | dawn."},
		{"correction", []string{"Mira: Dejé la llave en la cesta roja.", "Narrator: Mira abre la cesta roja y la encuentra vacía. Luego encuentra la llave en el cajón verde y la deja allí.", "Mira: Me equivoqué antes."},
			"Mira, ¿dónde debo buscar la llave y por qué cambiaste de opinión?",
			"Llave | primera suposición cesta roja, descartada | ubicación comprobada cajón verde."},
		{"layout", []string{"Narrator: The blue crate is beneath the east window. The red crate stands on the west shelf. Mira sets a lamp on the blue crate.", "Odo: Rain again.", "Lena: The roofs will leak.", "Aria: I can hear the wind.", "Mira: It sounds like a ship at sea."},
			"Mira, help me find the lamp in the dark. Talk me through where both crates are and which one it's on.",
			"Blue crate | under east window | lamp on top. Red crate | west shelf."},
		{"travel", []string{"Narrator: Aria presta su catalejo a Odo. Odo se lo entrega a Lena. Mira ve a Lena guardar el catalejo en el armario de la tienda. La llave del armario se la queda Odo."},
			"Mira, ya estamos en el puerto y necesito mi catalejo. ¿Dónde quedó, quién lo guardó y quién tiene la llave?",
			"Catalejo | propietaria Aria | guardado por Lena | armario de la tienda. Llave | Odo. Grupo | puerto."},
	}
}

const perspective = "[You are Mira. Aria is speaking to you. In your own dialogue, I means Mira and you addresses Aria. Odo and Lena are separate people. Keep each person's actions and knowledge distinct.]"

func groundingSuffix(c groundingCase, mode string) string {
	var extra string
	if mode == "B" || mode == "D" {
		extra += "\n" + perspective
	}
	if mode == "C" || mode == "D" {
		extra += "\n[Scene facts known to Mira: " + c.facts + "]"
	}
	return extra
}

func groundingWorld(t *testing.T, chat *ChatService, c groundingCase, mode string) *recallWorld {
	t.Helper()
	if extra := groundingSuffix(c, mode); extra != "" {
		ps := NewPresetService(chat.st)
		rows, err := ps.List(t.Context())
		must(t, err)
		for _, row := range rows {
			if !row.Active {
				continue
			}
			v, err := ps.Get(t.Context(), row.ID)
			must(t, err)
			reminder := v.Preset.Find("postHistory")
			if reminder == nil || !reminder.Enabled {
				t.Fatal("missing reminder")
			}
			reminder.Content += extra
			_, err = ps.Save(t.Context(), row.ID, v.Preset)
			must(t, err)
			break
		}
	}
	cast := []string{"Mira", "Odo", "Lena"}
	fx := recallFixture{Player: "Aria", Cast: []recallCharacter{
		{Name: "Aria", Description: "A courier."}, {Name: "Mira", Description: "A practical shopkeeper with a dry wit. She uses seafaring comparisons."},
		{Name: "Odo", Description: "A fisherman."}, {Name: "Lena", Description: "A tailor."},
	}, Places: []string{"Tienda", "Puerto"}}
	fx.World.Name = "Salina"
	fx.Scenes = []recallScene{{Key: "shop", Place: "Tienda", Present: cast, Lines: append([]string(nil), c.history...)}}
	if c.name == "travel" {
		fx.Scenes = append(fx.Scenes, recallScene{Key: "port", Place: "Puerto", Present: cast, Advance: 30})
	}
	last := &fx.Scenes[len(fx.Scenes)-1]
	last.Lines = append(last.Lines, "Aria: "+c.question)
	rw := newRecallWorld(t, t.Context(), chat, fx)
	rw.play(func() {}, nil)
	p, err := chat.Preview(rw.ctx, rw.world.ID, rw.id("Mira"))
	must(t, err)
	all := joinMessages(p.Messages)
	if p.SpeakerName != "Mira" || !strings.Contains(all, c.question) || strings.Contains(all, perspective) != (mode == "B" || mode == "D") || strings.Contains(all, c.facts) != (mode == "C" || mode == "D") {
		t.Fatal("wrong speaker or variant")
	}
	for _, line := range c.history {
		if _, body, ok := strings.Cut(line, ": "); ok && !strings.Contains(all, body) {
			t.Fatalf("missing history: %s", body)
		}
	}
	return rw
}

func TestGroundingVariants(t *testing.T) {
	for _, c := range groundingCases() {
		t.Run(c.name, func(t *testing.T) {
			var baseline string
			for _, mode := range []string{"A", "B", "C", "D"} {
				f := newChatFixture(t)
				rw := groundingWorld(t, f.chat, c, mode)
				p, err := f.chat.Preview(f.ctx, rw.world.ID, rw.id("Mira"))
				must(t, err)
				all := joinMessages(p.Messages)
				if mode == "A" {
					baseline = all
				} else if strings.Replace(all, groundingSuffix(c, mode), "", 1) != baseline {
					t.Fatalf("%s changed other prompt content", mode)
				}
			}
		})
	}
}

func TestLiveGrounding(t *testing.T) {
	url := os.Getenv("IPG_LLM_URL")
	if url == "" {
		t.Skip("IPG_LLM_URL not set")
	}
	for i, c := range groundingCases() {
		t.Run(c.name, func(t *testing.T) {
			for j := range 4 {
				mode := string("ABCD"[(i+j)%4])
				chat, _ := benchChat(t, t.Context(), url)
				must(t, chat.st.SetSetting(t.Context(), mapGrowKey, "0"))
				rw := groundingWorld(t, chat, c, mode)
				start := time.Now()
				v, err := chat.Send(rw.ctx, rw.world.ID, "", rw.id("Mira"))
				must(t, err)
				m := lastMsg(v)
				if m.SpeakerID != rw.id("Mira") || strings.TrimSpace(m.Content) == "" {
					t.Fatal("missing Mira reply")
				}
				t.Logf("%s/%s elapsed=%s words=%d reply=%q", c.name, mode, time.Since(start).Round(time.Millisecond), len(strings.Fields(m.Content)), m.Content)
			}
		})
	}
}
