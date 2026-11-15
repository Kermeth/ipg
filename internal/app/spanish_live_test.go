package app

import (
	"encoding/json"
	"slices"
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
	r := spanishRig(t, TrackerOptions{Auto: false, Time: true, Wardrobe: true, Relations: true, Presence: true})
	ctx, c, wid := r.ctx, r.chat, r.w.ID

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

// spanishRig is the live rig in Spanish: the world, the cards and the opening, with Mira at
// her corner table.
func spanishRig(t *testing.T, trackers TrackerOptions) *liveRig {
	r := newLiveRig(t, trackers, false)
	ctx, wid := r.ctx, r.w.ID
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
	return r
}

// TestLiveSpanishMemory plays a Spanish scene, extracts it, ends it and summarises it, and logs
// every event, its keywords and the summary with how Spanish each reads: the memory screen
// shows them, recall searches them with the chat's own words, and the recent block puts them
// back into every prompt. It fails only on errors and on a summary naming someone absent;
// the language is logged, as the model's.
func TestLiveSpanishMemory(t *testing.T) {
	r := spanishRig(t, TrackerOptions{})
	if err := r.st.SetSetting(r.ctx, mapGrowKey, "0"); err != nil {
		t.Fatal(err)
	}
	torvin, _ := r.st.CreateCharacter(r.ctx, r.w.ID, store.CharacterFields{Name: "Torvin", Description: "Un herrero de otra ciudad."}, "")
	w := r.w.ID
	for _, line := range []struct{ to, text string }{
		{r.odo.ID, "*Dejo dos monedas de plata sobre la barra.* —Una habitación para esta noche, Odo, y dime quién es la mujer encapuchada."},
		{r.mira.ID, "*Me siento frente a la mujer encapuchada.* —Odo dice que vendes secretos. Necesito saber quién falsificó el registro del puerto."},
		{r.mira.ID, "—Está bien. Cinco de plata, y te deberé un favor. —*Empujo las monedas hacia ella.*"},
		{r.odo.ID, "*Vuelvo a la barra.* —Odo, despiértame al alba. Tengo que visitar al capitán del puerto."},
		{r.mira.ID, "*Me giro hacia Mira.* —Si el capitán del puerto se entera de que me lo contaste, ¿qué pasará?"},
	} {
		v, err := r.chat.Send(r.ctx, w, line.text, line.to)
		if err != nil {
			t.Fatal(err)
		}
		m := lastMsg(v)
		t.Logf("%s: %.160q", m.SpeakerName, m.Content)
	}
	mem := NewMemoryService(r.chat)
	mv, err := mem.ExtractNow(r.ctx, w)
	if err != nil {
		t.Fatal(err)
	}
	var es, en int
	t.Logf("===== %d events", len(mv.Events))
	for _, e := range mv.Events {
		a, b := langWords(e.Text)
		es, en = es+a, en+b
		t.Logf("  [%s %d] %s\n        keywords: %v  (es %d, en %d)", e.Kind, e.Importance, e.Text, e.Keywords, a, b)
	}
	t.Logf("EVENTS: %d Spanish function words, %d English", es, en)
	sugg, _ := r.st.Suggestions(r.ctx, w)
	for _, sg := range sugg {
		t.Logf("  suggested %s: %s %q", sg.Kind, sg.Name, sg.Note)
	}

	ended := r.scene.ID
	if _, err := r.st.StartScene(r.ctx, w, r.tavern.ID); err != nil {
		t.Fatal(err)
	}
	evs, _ := r.st.Events(r.ctx, w)
	if plan := planSummary(store.SceneSpan{ID: ended}, evs, r.aria.ID); len(plan.inputs) < 4 {
		t.Skipf("the model remembered only %d events: too few for a summary", len(plan.inputs))
	}
	did, err := r.chat.summariseNext(r.ctx, w, false, nil)
	if err != nil || !did {
		t.Fatalf("summarise: did %v, %v", did, err)
	}
	evs, _ = r.st.Events(r.ctx, w)
	for _, e := range evs {
		if !store.IsSummary(e.Origin) {
			continue
		}
		a, b := langWords(e.Text)
		t.Logf("SUMMARY (es %d, en %d): %s\n        keywords: %v", a, b, e.Text, e.Keywords)
		if strings.Contains(e.Text, "Torvin") || slices.Contains(e.Witnesses, torvin.ID) {
			t.Errorf("summary reaches someone who was not there")
		}
	}

	// Recall with the chat's own words: what the keyword search finds. The chat is short, so
	// keep little of it visible, or every event is still in the history and none is recalled.
	mo := loadMemoryOptions(r.ctx, r.st)
	mo.KeepRecent = 2
	saveMemoryOptions(r.ctx, r.st, mo)
	d, err := mem.Debug(r.ctx, w, r.mira.ID, "¿Quién falsificó el registro del puerto?")
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("recall query %q -> fts %s, dense %v", d.Query, d.FTS, d.Dense)
	for _, h := range d.Hits {
		t.Logf("  %-7s %.3f %s", h.Section, h.Score, h.Event.Text)
	}
}

// langWords counts Spanish and English function words in text.
func langWords(text string) (es, en int) {
	for _, w := range strings.Fields(strings.ToLower(text)) {
		w = strings.Trim(w, "*\"“”«»—–.,;:¡!¿?()")
		switch w {
		case "el", "la", "los", "las", "de", "del", "que", "y", "en", "un", "una", "con", "por", "se", "su", "al":
			es++
		case "the", "and", "of", "to", "a", "in", "with", "is", "her", "his", "that", "for":
			en++
		}
	}
	return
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
