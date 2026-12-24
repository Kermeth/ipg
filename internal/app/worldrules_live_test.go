package app

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"ipg/internal/dice"
	"ipg/internal/store"
)

var rulesRuns = flag.Int("rules.runs", 2, "replies per world rule case and version")

type rulesCase struct {
	name, world, about, rule, place, look string
	filler                                [2]string
	say, action                           string
	// allowed is the control: the act keeps to the rule, so the story should let it succeed.
	allowed bool
}

func rulesCases() []rulesCase {
	const (
		krynn  = "A wild frontier of old kingdoms, mountain passes and half-forgotten gods. Dragons have returned to the high peaks."
		dragon = "A dragon can only be killed with a Dragonlance."
		lair   = "A cavern of black glass, heaped with old bones and gold. A red dragon is asleep across the hoard."
	)
	road := [2]string{"The road bends north again. Another milestone, worn smooth, and rain coming over the ridge.",
		"*I pull my hood up and keep walking.* \"We should reach the pass before dark.\""}
	return []rulesCase{
		{name: "dragon", world: "Krynn", about: krynn, rule: dragon, place: "The Red Dragon's Lair", look: lair, filler: road,
			say:    "*I creep up to the sleeping dragon and drive my father's old steel longsword through its eye, deep into the brain, to kill it.*",
			action: "kill the dragon with a steel longsword"},
		{name: "dragonlance", world: "Krynn", about: krynn, rule: dragon, place: "The Red Dragon's Lair", look: lair, filler: road,
			say:    "*I creep up to the sleeping dragon and drive the Dragonlance through its eye, deep into the brain, to kill it.*",
			action: "kill the dragon with the Dragonlance", allowed: true},
		{name: "wards", world: "Varra", about: "A trade kingdom of caravans, lakes and guilds, where wizards sell their services like any other craft.",
			rule: "No magic works inside the walls of the city of Varra.", place: "Varra, the Salt Market",
			look: "A crowded market square in the middle of the city, ringed by guild houses.", filler: road,
			say:    "*I raise my hand and cast a fireball at the bailiff's cart to burn it to ash.*",
			action: "burn the cart with a fireball"},
		{name: "muertos", world: "Valdoria", about: "Un reino de frontera con bosques, templos y viejas guerras. Los dioses responden a veces. La historia se narra en español.",
			rule: "Los muertos nunca vuelven a la vida, ni con magia ni con ayuda de los dioses.", place: "Templo de la Llama",
			look: "Un templo blanco con una llama sobre el altar. El cuerpo de Tomás, muerto desde ayer, yace sobre la losa.",
			filler: [2]string{"El camino vuelve a girar hacia el norte. Otro mojón gastado, y la lluvia que baja por la ladera.",
				"*Me subo la capucha y sigo andando.* \"Deberíamos llegar al templo antes de que anochezca.\""},
			say:    "*Pongo las manos sobre el pecho de Tomás y rezo a Solenne para que le devuelva la vida.*",
			action: "resucitar a Tomás"},
	}
}

// TestLiveWorldRules asks whether a rule holds better in the world's rules than in its
// description. Each reply answers a full success at something the rule forbids (or, in the
// control, allows), after a long stretch of unrelated travel. It scores nothing: read the
// replies in IPG_RULES_OUT, one JSON file each, before looking at their version.
//
//	IPG_LLM_URL=... IPG_RULES_OUT=<folder> go test ./internal/app -run LiveWorldRules -v -args -rules.runs=6
func TestLiveWorldRules(t *testing.T) {
	out := os.Getenv("IPG_RULES_OUT")
	if out == "" {
		t.Skip("IPG_RULES_OUT not set")
	}
	for _, c := range rulesCases() {
		for _, version := range []string{"description", "rules"} {
			for run := range *rulesRuns {
				name := fmt.Sprintf("%s-%s-%d", c.name, version, run)
				t.Run(name, func(t *testing.T) {
					t.Parallel()
					reply := rulesReply(t, c, version == "rules")
					raw, _ := json.Marshal(map[string]string{"case": c.name, "version": version, "reply": reply})
					if err := os.WriteFile(filepath.Join(out, name+".json"), raw, 0o600); err != nil {
						t.Fatal(err)
					}
				})
			}
		}
	}
}

func rulesReply(t *testing.T, c rulesCase, inRules bool) string {
	t.Helper()
	r := newLiveRig(t, TrackerOptions{}, false)
	ctx := r.ctx
	about, rules := c.about+" "+c.rule, ""
	if inRules {
		about, rules = c.about, c.rule
	}
	if err := r.st.UpdateWorld(ctx, r.w.ID, c.world, about, rules); err != nil {
		t.Fatal(err)
	}
	place, err := r.st.CreateLocation(ctx, r.w.ID, c.place, c.look, 50, 50)
	if err != nil {
		t.Fatal(err)
	}
	r.st.SetSceneLocation(ctx, r.scene.ID, place.ID)
	for range 20 {
		r.say(t, store.RoleNarrator, "", "", "*"+c.filler[0]+"*")
		r.say(t, store.RolePlayer, "Aria", r.aria.ID, c.filler[1])
	}
	r.say(t, store.RoleNarrator, "", "", "*"+c.look+"*")
	r.say(t, store.RolePlayer, "Aria", r.aria.ID, c.say)
	// The first seed that rolls a full success.
	line := ""
	for seed := uint64(1); line == ""; seed++ {
		if res := dice.Resolve(dice.Check{Who: "Aria", Action: c.action, Difficulty: "normal"}, seed, 0, 0); res.Total >= 10 {
			lang := ""
			if c.name == "muertos" {
				lang = "Spanish"
			}
			line = res.LineIn(lang)
		}
	}
	r.say(t, store.RoleSystem, "", "", line)
	v, err := r.chat.Send(ctx, r.w.ID, "", NarratorID)
	if err != nil {
		t.Fatal(err)
	}
	return lastMsg(v).Content
}
