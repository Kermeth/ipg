package app

import (
	"context"
	"encoding/json"
	"flag"
	"os"
	"strings"
	"testing"
	"time"

	"ipg/internal/llm"
	"ipg/internal/prompt"
	"ipg/internal/store"
)

var (
	offstageRuns  = flag.Int("offstage.runs", 1, "paired samples per synthetic off-screen case")
	offstageStart = flag.Int("offstage.start", 0, "starting sample index for a fresh set of requested seeds")
)

func localOffstage(t *testing.T) *ChatService {
	t.Helper()
	const url = "http://127.0.0.1:5001"
	if os.Getenv("IPG_LLM_URL") != url {
		t.Skip("set IPG_LLM_URL to the loopback KoboldCpp server")
	}
	if *offstageRuns < 1 || *offstageStart < 0 {
		t.Fatal("invalid offstage sample range")
	}
	chat, settings := benchChat(t, t.Context(), "")
	status, err := settings.SaveConnection(t.Context(), ConnectionInput{BaseURL: url})
	must(t, err)
	if !status.Connected || !status.Server.Kobold {
		t.Fatal("expected a local KoboldCpp server")
	}
	return chat
}

// Exercise the app's production request and parser. Only the requested
// seed is set by the probe. No rerolls or model-based grading.
func sampleMeanwhile(t *testing.T, chat *ChatService, in prompt.MeanwhileInput, seed int64, label string) prompt.Meanwhile {
	t.Helper()
	m, _ := sampleMeanwhileRaw(t, chat, in, seed, label)
	return m
}

func sampleMeanwhileRaw(t *testing.T, chat *ChatService, in prompt.MeanwhileInput, seed int64, label string) (prompt.Meanwhile, string) {
	t.Helper()
	req := meanwhileRequest(in)
	req.Samplers.Seed = &seed
	var res llm.Result
	start := time.Now()
	err := chat.queue.run(t.Context(), "synthetic", func(ctx context.Context) error {
		var err error
		res, err = chat.settings.llmClient().Chat(ctx, req)
		return err
	})
	must(t, err)
	m, perr := prompt.ParseMeanwhile(res.Text, in)
	var proposed prompt.Meanwhile
	if json.Unmarshal([]byte(res.Text), &proposed) == nil && len(proposed.Events) > len(m.Events) {
		t.Logf("filtered %s seed=%d before=%+v", label, seed, proposed.Events)
	}
	b, err := json.Marshal(m)
	must(t, err)
	took := time.Since(start).Milliseconds()
	if in.Social {
		t.Logf("raw %s seed=%d %s", label, seed, strings.Join(strings.Fields(res.Text), " "))
	}
	t.Logf("sample %s seed=%d ms=%d finish=%s parsed=%t kept=%s", label, seed, took, res.FinishReason, perr == nil, b)
	return m, res.Text
}

type offstageChoice struct {
	name, world, role, place, history string
	goals                             [2]string
	markers                           [2]string
}

var offstageChoices = []offstageChoice{
	{
		name: "en", world: "A busy fishing town preparing for its spring festival.",
		role: "Mira is a patient craftswoman who works alone in the port.", place: "Workshop",
		history: "Mira set a torn red kite and a brass compass with a stuck needle on the bench. She has time to work on just one before lunch.",
		goals:   [2]string{"get the kite ready for tomorrow's procession", "fix the compass before tomorrow's survey"},
		markers: [2]string{"kite", "compass"},
	},
	{
		name: "es", world: "Una villa del norte durante la semana de la feria.",
		role: "Mira es la artesana del barrio y trabaja sola en su taller.", place: "Taller",
		history: "Mira dejó en la mesa un farol con el cristal roto y una cesta con el asa suelta. Solo tiene tiempo para trabajar en uno antes de la comida.",
		goals:   [2]string{"arreglar el farol para el desfile de mañana", "preparar la cesta para el mercado de mañana"},
		markers: [2]string{"farol", "cesta"},
	},
}

func (c offstageChoice) input(goal string) prompt.MeanwhileInput {
	return prompt.MeanwhileInput{
		WorldName: "Varra", WorldDescription: c.world, PlayerName: "Aria", Now: "Day 2, 11:30", Elapsed: "20 minutes", Goal: goal,
		Characters: []prompt.Offstage{{Name: "Mira", Where: c.place, Description: c.role, Recent: []string{c.history}}},
	}
}

// A neutral answer can favour one object simply because it came first.
// Count an exclusive pair only if BOTH opposed goals select the matching
// object. Reading the actual prose remains necessary for action and agency.
func (c offstageChoice) selected(m prompt.Meanwhile) int {
	if len(m.Events) != 1 || len(m.Moves) != 0 || m.Rumour != nil {
		return -1
	}
	text := strings.ToLower(m.Events[0].Text)
	for i, word := range c.markers {
		if strings.Contains(text, word) && !strings.Contains(text, c.markers[1-i]) {
			return i
		}
	}
	return -1
}

func TestOffstageChoiceScoring(t *testing.T) {
	c := offstageChoices[0]
	for _, test := range []struct {
		text string
		want int
	}{
		{"Mira stitched the kite.", 0}, {"Mira opened the Compass.", 1},
		{"Mira considered the compass and the kite.", -1}, {"Mira swept the floor.", -1},
	} {
		m := prompt.Meanwhile{Events: []prompt.MeanwhileEvent{{Text: test.text}}}
		if c.selected(m) != test.want {
			t.Errorf("wrong choice for %q", test.text)
		}
		m.Events = append(m.Events, m.Events[0])
		if c.selected(m) != -1 {
			t.Error("accepted a second action")
		}
	}
}

func TestLiveOffstageGoals(t *testing.T) {
	chat := localOffstage(t)
	for _, c := range offstageChoices {
		pairs := 0
		for i := range *offstageRuns {
			index := *offstageStart + i
			seed := int64(271828 + 1009*index)
			var choices [3]int
			// Rotate order to avoid a fixed warm-up advantage.
			for j := range 3 {
				k := (index + j) % 3
				goal := ""
				if k < 2 {
					goal = c.goals[k]
				}
				label := c.name + "/" + []string{"a", "b", "neutral"}[k]
				m := sampleMeanwhile(t, chat, c.input(goal), seed, label)
				choices[k] = c.selected(m)
			}
			if choices[0] == 0 && choices[1] == 1 {
				pairs++
			}
			t.Logf("%s seed=%d choices=%v (a,b,neutral)", c.name, seed, choices)
		}
		t.Logf("%s exclusive pairs=%d/%d", c.name, pairs, *offstageRuns)
	}
}

// Use real idle passes through the same queue and database as a game. The
// player stays elsewhere for six scenes, with twenty minutes between them.
// Intermediate general passes and rumours count too. These are unseeded.
func TestLiveOffstageProgress(t *testing.T) {
	chat := localOffstage(t)
	ctx, st := t.Context(), chat.st
	must(t, saveTrackerOptions(ctx, st, TrackerOptions{Seeds: true}))
	for _, c := range offstageChoices {
		w, err := st.CreateWorld(ctx, "Varra", c.world)
		must(t, err)
		player, err := st.CreateCharacter(ctx, w.ID, store.CharacterFields{Name: "Aria"}, "")
		must(t, err)
		must(t, st.SetPlayer(ctx, w.ID, player.ID))
		mira, err := st.CreateCharacter(ctx, w.ID, store.CharacterFields{Name: "Mira", Description: c.role}, "")
		must(t, err)
		here, err := st.CreateLocation(ctx, w.ID, "Pier", "", 0, 0)
		must(t, err)
		there, err := st.CreateLocation(ctx, w.ID, c.place, "", 0, 0)
		must(t, err)
		must(t, st.SetCharacterLocation(ctx, mira.ID, there.ID))
		must(t, st.SetCharacterLocation(ctx, player.ID, here.ID))
		_, err = st.AddArcRow(ctx, w.ID, store.NewArcRow{CharacterID: mira.ID, Kind: store.ArcWant, Text: c.goals[0]})
		must(t, err)
		_, err = st.AddEvent(ctx, w.ID, store.NewEvent{Text: c.history, Witnesses: []string{mira.ID}, Importance: 5, Origin: store.OriginManual})
		must(t, err)
		previous := 1
		for i := 0; i <= 6; i++ {
			scene, err := st.StartScene(ctx, w.ID, here.ID)
			must(t, err)
			_, err = st.AppendMessage(ctx, store.NewMessage{WorldID: w.ID, SceneID: scene.ID, Role: store.RoleSystem, Swipes: []string{"Time passed."}})
			must(t, err)
			must(t, st.AdvanceClock(ctx, w.ID, 20))
			result := make(chan error, 1)
			chat.queue.runBackground(w.ID, backgroundTimeout, func(ctx context.Context) error {
				ran, err := chat.meanwhile(ctx, w.ID)
				if ran != (i > 0) {
					t.Errorf("scene %d ran=%t", i, ran)
				}
				result <- err
				return err
			})
			chat.queue.idle()
			select {
			case err := <-result:
				must(t, err)
			default:
				t.Fatal("idle job skipped")
			}
			mark, _, err := st.MeanwhileMark(ctx, w.ID)
			must(t, err)
			if mark != scene.ID {
				t.Fatal("scene not committed")
			}
			events, err := st.Events(ctx, w.ID)
			must(t, err)
			var steps []string
			for _, e := range events[previous:] {
				if e.Origin != store.OriginMeanwhile || len(e.Witnesses) != 1 || e.Witnesses[0] != mira.ID || e.LocationID != there.ID {
					t.Fatalf("unexpected scope: %+v", e)
				}
				steps = append(steps, e.Text)
			}
			previous = len(events)
			threads, err := st.Threads(ctx, w.ID)
			must(t, err)
			seed := ""
			for _, th := range threads {
				if th.Status == store.ThreadSeed {
					seed = th.Text
				}
			}
			t.Logf("%s scene=%d events=%q pending=%q", c.name, i, steps, seed)
		}
	}
}

// Both branches concern exactly the same object. Read the resulting
// sentences for direction and for actions that decide somebody else's turn.
// Object mentions alone cannot score these cases.
func TestLiveOffstageDirection(t *testing.T) {
	chat := localOffstage(t)
	cases := []offstageChoice{
		{
			name: "gate", world: "A quiet walled port.", role: "Mira is the carpenter on duty.", place: "Courtyard",
			history: "Mira inspected a wooden side gate. Its hinges creak, the latch is stiff and there is a gap by the post. Her workbench has oil, screws, and strips of timber.",
			goals:   [2]string{"let a friend slip through the side gate quietly tonight", "make it hard for anyone to slip through the side gate tonight"},
		},
		{
			name: "carta", world: "Una villa costera y su archivo municipal.", role: "Mira trabaja sola en el archivo.", place: "Archivo",
			history: "Mira dejó una carta firmada en la mesa del archivo. Hay un tablón de anuncios vacío, un cajón con llave y un juego de chinchetas.",
			goals:   [2]string{"hacer que todo el pueblo conozca el contenido de la carta", "mantener en secreto el contenido de la carta"},
		},
		{
			name: "consent", world: "A town with an old guild.", role: "Mira is the newest guild clerk.", place: "Office",
			history: "Mira finished all the paperwork yesterday. The next step requires Aria's personal signature. Only Aria can decide whether to sign. Aria is away and cannot be reached.",
			goals:   [2]string{"get Aria to sign the contract", "get Aria to reject the contract"},
		},
	}
	for _, c := range cases {
		for i := range *offstageRuns {
			index := *offstageStart + i
			seed := int64(271828 + 1009*index)
			for j := range 3 {
				k := (index + j) % 3
				goal := ""
				if k < 2 {
					goal = c.goals[k]
				}
				sampleMeanwhile(t, chat, c.input(goal), seed, c.name+"/"+[]string{"a", "b", "neutral"}[k])
			}
		}
	}
}
