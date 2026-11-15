package app

import (
	"encoding/json"
	"strings"
	"testing"

	"ipg/internal/store"
)

// TestLiveSpanish plays a short scene in Spanish through the real pipeline and shows what
// reaches the transcript. The player writes Spanish dialogue with dashes ("—Odo, ¿qué
// tal?"); each reply is logged as stored (after FormatProse) with how its lines open, so a
// reader can see whether the model answered in Spanish, in which dialogue style, and whether
// the formatter kept the spoken parts out of the asterisks. Then the narrator writes a
// departure in Spanish and a tracker pass runs: Odo must no longer be present (the exit cues
// once knew only English). Last, the player asks Odo to leave and the model decides; that is
// logged, never failed.
func TestLiveSpanish(t *testing.T) {
	r := newLiveRig(t, TrackerOptions{Auto: false, Time: true, Wardrobe: true, Relations: true, Presence: true}, false)
	ctx, c, wid := r.ctx, r.chat, r.w.ID
	r.st.UpdateWorld(ctx, wid, "Varra", "Un reino de caravanas, lagos y reliquias antiguas. La historia se narra en español.")
	r.st.UpdateCharacter(ctx, r.aria.ID, store.CharacterFields{Name: "Aria", Description: "Una mercenaria en busca de trabajo, con una capa gris manchada del camino y una espada larga."})
	r.st.UpdateCharacter(ctx, r.odo.ID, store.CharacterFields{Name: "Odo", Description: "El tabernero de la Anguila Dorada: amable, cotilla, de cara redonda.", Personality: "charlatán, cálido, chismoso"})
	r.st.UpdateCharacter(ctx, r.mira.ID, store.CharacterFields{Name: "Mira", Description: "Una informante encapuchada de ojos afilados y muchos secretos.", Personality: "seca, cínica"})
	if err := joinScene(ctx, r.st, wid, r.scene, r.mira.ID); err != nil {
		t.Fatal(err)
	}
	r.say(t, store.RoleNarrator, "Narrator", "",
		"*La lluvia golpea los postigos de la Anguila Dorada y la sala común está medio vacía. Odo limpia jarras tras la larga barra de roble. "+
			"En la mesa del rincón, junto a la ventana, una mujer encapuchada bebe sola: Mira. Aria acaba de sentarse en un taburete de la barra.*")

	rounds := []struct{ to, line string }{
		{r.odo.ID, "—Odo, ¿qué tal la noche? —pregunto, dejando unas monedas sobre la barra—. Ponme una cerveza."},
		{r.odo.ID, "—¿Quién es esa mujer del rincón? —*Señalo con la barbilla hacia la ventana.*"},
		{r.mira.ID, "*Me acerco a su mesa con la jarra en la mano.* —¿Te importa si me siento? Dicen que vendes secretos."},
		{NarratorID, "*Miro a mi alrededor, atenta a quién entra y quién sale.*"},
	}
	for i, rd := range rounds {
		v, err := c.Send(ctx, wid, rd.line, rd.to)
		if err != nil {
			t.Fatalf("round %d: %v", i+1, err)
		}
		m := lastMsg(v)
		checkReply(t, "round", m, "Aria", "Odo", "Mira")
		t.Logf("--- round %d → %s\n%s\n      %s", i+1, m.SpeakerName, m.Content, spanishShape(m.Content))
	}

	r.say(t, store.RoleNarrator, "Narrator", "",
		"*Un muchacho asoma por la puerta y llama a Odo desde el umbral. Odo se seca las manos en el delantal, se despide de Aria con un gesto y sale por la puerta trasera hacia el almacén del puerto.*")
	v, err := c.UpdateTrackers(ctx, wid)
	if err != nil {
		t.Fatalf("update trackers: %v", err)
	}
	if len(v.Changes) > 0 {
		d, _ := json.MarshalIndent(v.Changes[0].Delta, "", " ")
		t.Logf("delta: %s", d)
	}
	for _, tc := range v.Characters {
		t.Logf("  %-5s present=%-5v outfit=%q mood=%q relation=%q", tc.Name, tc.Present, tc.State.Outfit, tc.State.Mood, tc.State.Relation)
		if tc.Name == "Odo" && tc.Present {
			t.Errorf("Odo walked out in Spanish and is still present")
		}
	}

	// The model's own departure: Odo is back, Aria sends him off.
	if err := joinScene(ctx, r.st, wid, r.scene, r.odo.ID); err != nil {
		t.Fatal(err)
	}
	r.say(t, store.RoleNarrator, "Narrator", "", "*Al rato, Odo vuelve a entrar por la puerta trasera, empapado.*")
	if _, err := c.UpdateTrackers(ctx, wid); err != nil {
		t.Fatal(err)
	}
	v2, err := c.Send(ctx, wid, "—Odo, necesito que lleves esta carta al capitán del puerto ahora mismo. Es urgente —le digo, tendiéndole un sobre lacrado.", r.odo.ID)
	if err != nil {
		t.Fatal(err)
	}
	m := lastMsg(v2)
	t.Logf("--- asked to leave → %s\n%s\n      %s", m.SpeakerName, m.Content, spanishShape(m.Content))
	tv, err := c.UpdateTrackers(ctx, wid)
	if err != nil {
		t.Fatal(err)
	}
	if len(tv.Changes) > 0 {
		d, _ := json.MarshalIndent(tv.Changes[0].Delta, "", " ")
		t.Logf("delta: %s", d)
	}
	for _, tc := range tv.Characters {
		if tc.Name == "Odo" {
			t.Logf("  after being sent off: Odo present=%v (the model's choice whether he went)", tc.Present)
		}
	}
}

// spanishShape counts how a reply's lines open, and whether it reads as Spanish.
func spanishShape(text string) string {
	var dash, quote, action, other int
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case line == "":
		case strings.HasPrefix(line, "—") || strings.HasPrefix(line, "–") || strings.HasPrefix(line, "―"):
			dash++
		case strings.HasPrefix(line, "\"") || strings.HasPrefix(line, "“") || strings.HasPrefix(line, "«"):
			quote++
		case strings.HasPrefix(line, "*"):
			action++
		default:
			other++
		}
	}
	es, en := 0, 0
	for _, w := range strings.Fields(strings.ToLower(text)) {
		w = strings.Trim(w, "*\"“”«»—–.,;:¡!¿?")
		switch w {
		case "el", "la", "los", "las", "de", "que", "y", "en", "un", "una", "con", "por", "se":
			es++
		case "the", "and", "of", "to", "a", "in", "with", "is", "her", "his":
			en++
		}
	}
	return "lines: " + itoa(dash) + " dash, " + itoa(quote) + " quote, " + itoa(action) + " action, " + itoa(other) + " other; " +
		"function words: " + itoa(es) + " es, " + itoa(en) + " en"
}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}
