package app

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"ipg/internal/dice"
	"ipg/internal/prompt"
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
	// A pass reads a bounded batch, and only the one that reaches the live end moves anyone.
	for v.Unread > 0 {
		if v, err = c.UpdateTrackers(ctx, wid); err != nil {
			t.Fatalf("update trackers: %v", err)
		}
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
	r.st.UpdateWorld(ctx, wid, "Varra", "Un reino de caravanas, lagos y reliquias antiguas. La historia se narra en español.", "")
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

// TestLiveSpanishArc plays TestLiveArcPass's betrayal scene in Spanish, then runs the arc pass
// and logs every line it wrote, with how Spanish each reads. It fails only on errors and on
// growth given to the player.
func TestLiveSpanishArc(t *testing.T) {
	r := spanishRig(t, TrackerOptions{})
	if err := r.st.SetSetting(r.ctx, mapGrowKey, "0"); err != nil {
		t.Fatal(err)
	}
	w := r.w.ID
	send := func(to, text string) {
		v, err := r.chat.Send(r.ctx, w, text, to)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("%s: %.160q", lastMsg(v).SpeakerName, lastMsg(v).Content)
	}
	send(r.mira.ID, "*Me siento frente a la mujer encapuchada.* —Mira. Dicen que no te fías de nadie. Necesito un nombre: ¿quién falsificó el registro del puerto?")
	send(r.mira.ID, "—No soy de la Guardia. Solo quiero al falsificador. —*Deslizo cinco monedas de plata hacia ella.*")
	send(r.odo.ID, "*Levanto la vista hacia la barra.* —Odo, ¿acabas de hacer una seña a esos guardias de la puerta?")
	r.say(t, store.RoleNarrator, "Narrator", "", "*Dos guardias entran a empujones y Odo señala directamente a Mira.* —Es ella. La informante.")
	send(r.mira.ID, "*Me levanto y me pongo entre Mira y los guardias, con la mano en la espada.* —Viene conmigo. Atrás.")
	r.say(t, store.RoleSystem, "", "", "[🎲 Aria — plantar cara a los guardias (normal): 5 + 6 = 11, success]")
	r.say(t, store.RoleNarrator, "Narrator", "", "*Los guardias dudan ante el acero de la mercenaria y salen de nuevo a la lluvia. Mira mira fijamente a Aria, y luego a Odo.*")
	send(r.mira.ID, "*Vuelvo a sentarme, respirando con fuerza.* —Odo te ha vendido. No me debes nada, pero ahora me vendría bien ese nombre.")

	if _, err := NewMemoryService(r.chat).ExtractNow(r.ctx, w); err != nil {
		t.Fatal(err)
	}
	if _, err := r.st.StartScene(r.ctx, w, r.tavern.ID); err != nil {
		t.Fatal(err)
	}
	evs, _ := r.st.Events(r.ctx, w)
	for _, e := range evs {
		t.Logf("  - (%d) %s", e.Importance, e.Text)
	}
	did, err := r.chat.arcNext(r.ctx, w, false)
	if err != nil || !did {
		t.Fatalf("arc: did %v, %v", did, err)
	}
	var es, en int
	arcs := NewArcService(r.chat)
	for _, c := range []store.Character{r.mira, r.odo, r.aria} {
		v, err := arcs.View(r.ctx, w, c.ID)
		if err != nil {
			t.Fatal(err)
		}
		log := func(kind, text string) {
			a, b := langWords(text)
			es, en = es+a, en+b
			t.Logf("%s %s: %s  (es %d, en %d)", c.Name, kind, text, a, b)
		}
		for _, e := range v.Live {
			log(e.Kind, e.Text)
		}
		for _, x := range v.Reflections {
			log("reflection", x.Text)
		}
		for _, o := range v.Offers {
			log("offered "+o.Kind, o.Text)
		}
		if c.ID == r.aria.ID && (len(v.Live) > 0 || len(v.Reflections) > 0) {
			t.Errorf("the player was given growth: %+v %+v", v.Live, v.Reflections)
		}
	}
	t.Logf("ARC: %d Spanish function words, %d English", es, en)
}

// TestLiveSpanishMeanwhile runs the meanwhile pass after a journey, with Spanish memories for
// the two people left behind, and logs what they did and the rumour, with how Spanish each
// reads.
func TestLiveSpanishMeanwhile(t *testing.T) {
	r := spanishRig(t, TrackerOptions{Seeds: true})
	ctx, st, w := r.ctx, r.st, r.w.ID
	temple, _ := st.CreateLocation(ctx, w, "Templo", "El Templo de Varra.", 0, 0)
	road, _ := st.CreateLocation(ctx, w, "Camino del Norte", "El camino de las caravanas.", 0, 0)
	st.Connect(ctx, w, r.tavern.ID, temple.ID, 15)
	st.Connect(ctx, w, r.tavern.ID, road.ID, 240)
	leaveScene(ctx, st, w, r.scene, r.mira.ID)
	st.SetCharacterLocation(ctx, r.mira.ID, temple.ID)
	r.say(t, store.RolePlayer, "Aria", r.aria.ID, "*Me marcho con la caravana.*")
	st.AddEvent(ctx, w, store.NewEvent{Text: "Mira le contó a Aria que la caravana lleva la Piedra Solar robada de Varra.", Importance: 8, Witnesses: []string{r.aria.ID, r.mira.ID}, Clock: 480})
	st.AddEvent(ctx, w, store.NewEvent{Text: "Odo mandó a Aria a ver al capitán Brannoc para trabajar en la caravana.", Importance: 4, Witnesses: []string{r.aria.ID, r.odo.ID}, Clock: 480})
	st.SetMeanwhileMark(ctx, w, r.scene.ID, 480)
	next, _ := st.StartScene(ctx, w, road.ID)
	st.SetCharacterLocation(ctx, r.aria.ID, road.ID)
	leaveScene(ctx, st, w, r.scene, r.odo.ID)
	st.SetCharacterLocation(ctx, r.odo.ID, r.tavern.ID)
	st.AdvanceClock(ctx, w, 240)
	st.AppendMessage(ctx, store.NewMessage{WorldID: w, SceneID: next.ID, Role: store.RoleSystem, Swipes: []string{"Aria viajó al Camino del Norte en 4 horas."}})

	ran, err := r.chat.meanwhile(ctx, w)
	if err != nil || !ran {
		t.Fatalf("meanwhile: ran=%v err=%v", ran, err)
	}
	evs, _ := st.Events(ctx, w)
	for _, e := range evs {
		if e.Origin == store.OriginMeanwhile {
			a, b := langWords(e.Text)
			t.Logf("meanwhile (es %d, en %d): %s", a, b, e.Text)
		}
	}
	threads, _ := st.Threads(ctx, w)
	for _, th := range threads {
		a, b := langWords(th.Text)
		t.Logf("thread %s (es %d, en %d): %s", th.Status, a, b, th.Text)
	}
}

// TestLiveSpanishIdeas runs the calls that write what the player reads outside the story
// (scene ideas, a scene wish, character sparks, conceive, the card tidy) on a Spanish world,
// and logs every text with how Spanish it reads. It fails only on errors and on a tidied
// description that lost its English labels, which Go reads.
func TestLiveSpanishIdeas(t *testing.T) {
	r := spanishRig(t, TrackerOptions{})
	ctx, w := r.ctx, r.w.ID
	r.say(t, store.RolePlayer, "Aria", r.aria.ID, "*Me acerco a la mesa de Mira y me siento sin pedir permiso.* —¿Tú eres la que sabe cosas del puerto?")
	r.say(t, store.RoleCharacter, "Mira", r.mira.ID, "*Mira levanta la vista despacio.* \"Depende de quién pregunte y de cuánto pague. La caravana del capitán Brannoc sale mañana, y no lleva solo especias.\"")
	r.say(t, store.RolePlayer, "Aria", r.aria.ID, "*Dejo tres monedas de plata sobre la mesa.* —Pago bien. ¿Qué lleva?")
	r.say(t, store.RoleCharacter, "Mira", r.mira.ID, "*Mira cubre las monedas con la mano y baja la voz.* \"La Piedra Solar, robada del templo. Y Odo lo sabe, aunque se haga el tonto.\"")
	report := func(what, text string) {
		es, en := langWords(text)
		t.Logf("%s [es %d / en %d]: %s", what, es, en, text)
	}
	cards, err := r.chat.SuggestScenes(ctx, w, SceneRequest{})
	if err != nil {
		t.Fatalf("scene ideas: %v", err)
	}
	for _, c := range cards {
		report("scene "+c.Direction, c.Title+" — "+c.Pitch)
	}
	sc, err := r.chat.load(ctx, w)
	if err != nil {
		t.Fatal(err)
	}
	wish, err := r.chat.readWish(ctx, r.settings.llmClient(), sc, SceneChoice{ReadWish: true,
		Pitch: "Aria sigue a Odo hasta el almacén del puerto, donde se reúne con un contrabandista."})
	if err != nil {
		t.Logf("wish: %v", err)
	} else {
		about := ""
		if wish.NewPlace != nil {
			about = wish.NewPlace.Name + ": " + wish.NewPlace.About
		}
		for _, n := range wish.Newcomers {
			about += " | " + n.Name + ": " + n.Idea
		}
		report("wish", about)
	}
	sparks, err := r.chat.SuggestCharacters(ctx, w, "", map[string]int{"secret": 2, "quirk": 3})
	if err != nil {
		t.Fatalf("sparks: %v", err)
	}
	for _, s := range sparks {
		report("spark "+s.Direction, s.Name+" — "+s.Pitch+" ("+s.Bond+")")
	}
	born, err := r.chat.Conceive(ctx, w, ConceiveRequest{Idea: "un herrero retirado que forjó la espada de Aria", Traits: map[string]int{"want": 1, "flaw": 2}})
	if err != nil {
		t.Fatalf("conceive: %v", err)
	}
	report("conceive "+born.Fields.Name, born.Fields.Description)
	report("conceive core", born.Fields.Core+" / "+born.Outfit)
	for _, p := range born.Backstory {
		report("conceive past", p.Text)
	}
	card, _ := r.st.CreateCharacter(ctx, w, store.CharacterFields{Name: "Selene",
		Description: "Selene es la sacerdotisa del Templo de Varra. Tiene cuarenta años, el pelo plateado recogido en una trenza y una " +
			"cicatriz en la mano izquierda. Es severa con los novicios pero tierna con los huérfanos que acoge. Guarda un secreto: " +
			"fue ella quien dejó entrar a los ladrones que robaron la Piedra Solar, porque la amenazaron con matar a su hermano.",
		Personality: "seria, protectora, culpable, orgullosa"}, "")
	tidied, err := r.chat.TidyCard(ctx, w, card.ID)
	if err != nil {
		t.Fatalf("tidy: %v", err)
	}
	report("tidy", tidied.Character.Description)
	report("tidy core", tidied.Character.Core)
	if prompt.LookOf(tidied.Character.Description) == "" {
		t.Errorf("the tidied description has no Look: paragraph Go can find")
	}
}

// TestLiveSpanishRoll has Odo roll in the middle of a Spanish reply: the roll line is written
// in Spanish and the model continues from it; the reply is logged with how Spanish it reads.
func TestLiveSpanishRoll(t *testing.T) {
	r := spanishRig(t, TrackerOptions{})
	ctx, w := r.ctx, r.w.ID
	r.say(t, store.RolePlayer, "Aria", r.aria.ID, "—Odo, ¿puedes atrapar esa jarra antes de que caiga?")
	r.say(t, store.RoleCharacter, "Odo", r.odo.ID, "*Odo se lanza por encima de la barra, estirando el brazo hacia la jarra que cae.*")
	sc, err := r.chat.load(ctx, w)
	if err != nil {
		t.Fatal(err)
	}
	last := sc.msgs[len(sc.msgs)-1]
	odo := r.odo
	if err := r.chat.settleRoll(ctx, w, last.ID, speaker{char: &odo}, dice.Marker{Who: "Odo", Action: "atrapar la jarra al vuelo", Difficulty: "hard"}); err != nil {
		t.Fatal(err)
	}
	msg, _ := r.st.Message(ctx, last.ID)
	es, en := langWords(msg.Content)
	t.Logf("[es %d / en %d]\n%s", es, en, msg.Content)
	if !strings.Contains(msg.Content, "(difícil)") {
		t.Errorf("the roll line is not in Spanish")
	}
}
