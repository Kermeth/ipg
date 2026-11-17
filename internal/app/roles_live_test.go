package app

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"ipg/internal/prompt"
	"ipg/internal/store"
)

// rolesScript is three short scenes at an inn whose keeper the story never names, with a band
// of bandits, a creature and a named stranger in the talk.
type rolesScript struct {
	inn, innAbout, market, marketAbout string
	// role is the keeper's job as the story says it ("innkeeper", "posadero").
	role string
	// groups are words of bands and creatures that must never be suggested as people.
	groups []string
	// scenes are the lines of each scene: a line opening with "> " is the player's.
	scenes [3][]string
}

// TestLiveNamedRoles plays the scenes in English and extracts each for real. It checks that
// groups and creatures are not suggested, that the innkeeper is one role-only suggestion
// counted in scenes, that drafting names them, and that after adoption the innkeeper is the
// new character, remembers what they were there for, and is never suggested again.
func TestLiveNamedRoles(t *testing.T) {
	playNamedRoles(t, rolesScript{
		inn: "Rusty Anchor", innAbout: "A low inn by the fish market, smelling of tar and stew.",
		market: "Fish Market", marketAbout: "Stalls of the morning catch.",
		role:   "innkeeper",
		groups: []string{"bandit", "siren", "fishermen", "sailors", "guards"},
		scenes: [3][]string{{
			"> *I shake the rain off my cloak and sit at the bar of the Rusty Anchor.* Something hot, please.",
			"The innkeeper, a broad man with flour on his forearms, slides a bowl of fish stew across the bar. \"Eat while it's hot. You came up the north road? Bandits have been taking carts there all month.\"",
			"> I did. Saw a burned wagon by the ford. Who's behind it?",
			"The innkeeper lowers his voice. \"Nobody knows. And the fishermen won't sail past the point after dark either. They swear a siren sings out there and drags men under.\"",
			"> A siren. *I laugh.* You believe that?",
			"A sharp-tongued fishwife at the next table cuts in. \"Laugh all you like. My man heard her. I'm Sela, and I don't lie.\" The innkeeper shrugs and refills Aria's cup.",
			"> *I raise my cup to Sela.* Then I'll keep away from the point.",
			"The innkeeper wipes the bar and tells Aria a room upstairs costs three copper, breakfast included.",
		}, {
			"> *I come down for breakfast.* Morning. Any news from the road?",
			"The innkeeper sets down bread and smoked herring. \"A caravan master came in at dawn. Lost two wagons to the same bandits. He's offering coin to anyone who rides guard.\"",
			"> Where do I find him?",
			"\"Fish market, by the ice house,\" the innkeeper says, tapping the bar. \"Tell him the Anchor sent you. And pay me for the room first.\"",
			"> *I count out three copper.* Fair enough.",
			"The innkeeper pockets the coins with a grunt of thanks and goes back to his kettle.",
		}, {
			"> *I come back at dusk, mud to the knees.* The caravan master hired me. Stew?",
			"The innkeeper grins and ladles a bowl. \"Told you he'd pay. Sit, you look half drowned.\"",
			"> Any word on the bandits?",
			"\"Only that they've moved south of the ford,\" the innkeeper says. \"Mind yourself out there.\"",
		}},
	})
}

// TestLiveNamedRolesSpanish plays the same story in Spanish.
func TestLiveNamedRolesSpanish(t *testing.T) {
	playNamedRoles(t, rolesScript{
		inn: "El Ancla Oxidada", innAbout: "Una posada baja junto al mercado de pescado, que huele a brea y a guiso.",
		market: "Mercado de Pescado", marketAbout: "Puestos con la pesca de la mañana.",
		role:   "posadero",
		groups: []string{"bandid", "sirena", "pescadores", "marineros", "guardias"},
		scenes: [3][]string{{
			"> *Me sacudo la lluvia de la capa y me siento en la barra del Ancla Oxidada.* Algo caliente, por favor.",
			"El posadero, un hombre corpulento con harina en los antebrazos, desliza un cuenco de guiso de pescado por la barra. «Cómetelo mientras está caliente. ¿Vienes por el camino del norte? Los bandidos llevan todo el mes asaltando carros allí.»",
			"> Sí. Vi un carro quemado junto al vado. ¿Quién está detrás?",
			"El posadero baja la voz. «Nadie lo sabe. Y los pescadores tampoco salen más allá del cabo de noche. Juran que allí canta una sirena que arrastra a los hombres al fondo.»",
			"> Una sirena. *Me río.* ¿Tú te lo crees?",
			"Una pescadera de lengua afilada, en la mesa de al lado, interviene. «Ríete lo que quieras. Mi marido la oyó. Me llamo Sela y no miento.» El posadero se encoge de hombros y vuelve a llenar la copa de Aria.",
			"> *Levanto la copa hacia Sela.* Entonces me mantendré lejos del cabo.",
			"El posadero limpia la barra y le dice a Aria que una habitación arriba cuesta tres cobres, con el desayuno incluido.",
		}, {
			"> *Bajo a desayunar.* Buenos días. ¿Alguna noticia del camino?",
			"El posadero deja pan y arenques ahumados. «Un jefe de caravana llegó al alba. Ha perdido dos carros por culpa de los mismos bandidos. Paga a quien haga de escolta.»",
			"> ¿Dónde lo encuentro?",
			"«En el mercado de pescado, junto a la casa del hielo», dice el posadero, golpeando la barra. «Dile que te manda el Ancla. Y págame antes la habitación.»",
			"> *Cuento tres cobres.* Me parece justo.",
			"El posadero se guarda las monedas con un gruñido de agradecimiento y vuelve a su caldero.",
		}, {
			"> *Vuelvo al anochecer, con barro hasta las rodillas.* El jefe de la caravana me ha contratado. ¿Guiso?",
			"El posadero sonríe y sirve un cuenco. «Te dije que pagaría. Siéntate, pareces medio ahogada.»",
			"> ¿Alguna noticia de los bandidos?",
			"«Solo que se han ido al sur del vado», dice el posadero. «Ten cuidado ahí fuera.»",
		}},
	})
}

func playNamedRoles(t *testing.T, sc rolesScript) {
	r := newLiveRig(t, TrackerOptions{}, false)
	ctx, c, wid := r.ctx, r.chat, r.w.ID
	inn, _ := r.st.CreateLocation(ctx, wid, sc.inn, sc.innAbout, 300, 0)
	market, _ := r.st.CreateLocation(ctx, wid, sc.market, sc.marketAbout, 320, 40)

	scene := func(at store.Location) {
		t.Helper()
		s, err := r.st.StartScene(ctx, wid, at.ID)
		if err != nil {
			t.Fatal(err)
		}
		if err := joinScene(ctx, r.st, wid, s, r.aria.ID); err != nil {
			t.Fatal(err)
		}
	}
	play := func(lines []string) {
		for _, l := range lines {
			if p, ok := strings.CutPrefix(l, "> "); ok {
				r.say(t, store.RolePlayer, "Aria", r.aria.ID, p)
			} else {
				r.say(t, store.RoleNarrator, "Narrator", "", l)
			}
		}
	}
	extract := func(label string) {
		t.Helper()
		start := time.Now()
		for {
			more, err := c.extractNext(ctx, wid, true)
			if err != nil {
				t.Fatalf("%s: extract: %v", label, err)
			}
			if !more {
				break
			}
		}
		t.Logf("%s: extracted in %s", label, time.Since(start).Round(time.Millisecond))
		evs, _ := r.st.Events(ctx, wid)
		for _, e := range evs {
			t.Logf("  event %q characters=%v", e.Text, e.Characters)
		}
		gs, _ := r.st.Suggestions(ctx, wid)
		for _, g := range gs {
			t.Logf("  suggestion kind=%s name=%q role=%q at=%s mentions=%d scenes=%d nudged=%v note=%q",
				g.Kind, g.Name, g.Role, g.LocationID, g.Mentions, g.Scenes, g.Nudged, g.Note)
		}
	}
	keeperRow := func() (store.Suggestion, bool) {
		gs, _ := r.st.Suggestions(ctx, wid)
		for _, g := range gs {
			if roleOnly(g) && g.LocationID == inn.ID && prompt.SameRole(g.Role, sc.role) {
				return g, true
			}
		}
		return store.Suggestion{}, false
	}
	noGroups := func(label string) {
		t.Helper()
		gs, _ := r.st.Suggestions(ctx, wid)
		for _, g := range gs {
			n := strings.ToLower(g.Name + " " + g.Role)
			for _, bad := range sc.groups {
				if g.Kind == "person" && strings.Contains(n, bad) {
					t.Errorf("%s: a group or creature suggested as a person: %+v", label, g)
				}
			}
		}
	}

	scene(inn)
	play(sc.scenes[0])
	extract("scene 1")
	noGroups("scene 1")
	if g, ok := keeperRow(); !ok {
		t.Errorf("scene 1: no role-only %s at %s", sc.role, sc.inn)
	} else if g.Scenes != 1 || g.Nudged {
		t.Errorf("scene 1: %s = %+v", sc.role, g)
	}

	scene(inn)
	play(sc.scenes[1])
	extract("scene 2")
	noGroups("scene 2")
	g, ok := keeperRow()
	if !ok {
		t.Fatalf("scene 2: no role-only %s at %s", sc.role, sc.inn)
	}
	if g.Scenes != 2 || !g.Nudged {
		t.Errorf("scene 2: %s not counted in two scenes and offered: %+v", sc.role, g)
	}
	// The bandits, talked of in both scenes, are a lore suggestion the Memory screen shows.
	bandits := false
	for _, s := range mustLiveSuggestions(t, r) {
		if s.Kind == prompt.MentionGroup && strings.Contains(strings.ToLower(s.Name), sc.groups[0]) {
			bandits = true
			t.Logf("bandits as lore: %+v (shown: %v)", s, worthShowing(s))
			if s.Scenes < 2 {
				t.Errorf("scene 2: the bandits not counted in both scenes: %+v", s)
			}
		}
	}
	if !bandits {
		t.Errorf("scene 2: the bandits are not a group suggestion")
	}

	start := time.Now()
	draft, err := c.DraftSuggested(ctx, wid, g.ID)
	if err != nil {
		t.Fatalf("draft: %v", err)
	}
	b, _ := json.MarshalIndent(draft, "", " ")
	t.Logf("draft in %s: %s", time.Since(start).Round(time.Millisecond), b)
	if n := strings.ToLower(draft.Name); n == "" || strings.Contains(n, sc.role) {
		t.Errorf("draft name = %q", draft.Name)
	}
	if !strings.Contains(draft.Role, sc.role) {
		t.Errorf("draft role = %q", draft.Role)
	}
	// Adopted while the scene is elsewhere, they stay at the inn.
	scene(market)
	keeper, err := c.AdoptSuggested(ctx, wid, g.ID, draft, false)
	if err != nil {
		t.Fatalf("adopt: %v", err)
	}
	evs, _ := r.st.Events(ctx, wid)
	saw := 0
	for _, e := range evs {
		for _, w := range e.Witnesses {
			if w == keeper.ID {
				saw++
			}
		}
	}
	t.Logf("adopted %s (%s) at %s, witness of %d events", keeper.Name, keeper.Role, keeper.LocationID, saw)
	if saw == 0 {
		t.Errorf("the adopted %s remembers nothing", sc.role)
	}

	scene(inn)
	play(sc.scenes[2])
	extract("scene 3")
	if g, ok := keeperRow(); ok {
		t.Errorf("scene 3: the %s suggested again: %+v", sc.role, g)
	}
	evs, _ = r.st.Events(ctx, wid)
	named := 0
	for _, e := range evs {
		for _, n := range e.Characters {
			if prompt.SameName(n, keeper.Name) {
				named++
			}
		}
	}
	t.Logf("events naming %s: %d", keeper.Name, named)
	if named == 0 {
		t.Logf("  note: scene 3's events still call them the %s (recall bridges it through the role)", sc.role)
	}
}

func mustLiveSuggestions(t *testing.T, r *liveRig) []store.Suggestion {
	t.Helper()
	gs, err := r.st.Suggestions(r.ctx, r.w.ID)
	if err != nil {
		t.Fatal(err)
	}
	return gs
}
