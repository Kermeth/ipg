package app

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"testing"

	"ipg/internal/llm"
	"ipg/internal/prompt"
	"ipg/internal/store"
)

// hookRig is a story with material for the next scene: an ended scene with a summary, open
// threads (one stale), an unheard rumour, arc wants and a change toward the player, tracked
// moods, a recurring person with no card, an absent priest, and a scene that ended on a miss.
func hookRig(t *testing.T) *liveRig {
	t.Helper()
	r := newLiveRig(t, TrackerOptions{}, false)
	ctx, st, w := r.ctx, r.st, r.w
	aldric, _ := st.CreateCharacter(ctx, w.ID, store.CharacterFields{Name: "Aldric",
		Description: "Brother Aldric, a soft-spoken priest of the Temple of Varra.", Personality: "gentle, evasive, ashamed of what the temple hides"}, "")
	ruins, _ := st.CreateLocation(ctx, w.ID, "Lake Ruins", "Broken pillars of an old shrine on the shore of Lake Morrow, half in the reeds.", 300, 200)
	market, _ := st.CreateLocation(ctx, w.ID, "Market Square", "Stalls of fish, silk and ore under striped awnings.", 200, 0)
	temple, _ := st.CreateLocation(ctx, w.ID, "Temple of Varra", "White stone, incense, and too many locked doors.", 120, -80)
	st.Connect(ctx, w.ID, r.tavern.ID, market.ID, 10)
	st.Connect(ctx, w.ID, market.ID, ruins.ID, 90)
	st.Connect(ctx, w.ID, market.ID, temple.ID, 15)
	st.SetCharacterLocation(ctx, r.mira.ID, market.ID)
	st.SetCharacterLocation(ctx, aldric.ID, temple.ID)

	// Scene one, in the tavern: the job.
	r.say(t, store.RoleNarrator, "Narrator", "", "The Gilded Eel is loud tonight. Odo polishes a mug and watches Aria over it.")
	r.say(t, store.RoleCharacter, "Odo", r.odo.ID, "\"A merchant, Marrow, lost a caravan by the lake. Mira knows more.\" *He lowers his voice.* \"And if Varek's men come asking for me, I'm not here.\"")
	r.say(t, store.RolePlayer, "Aria", r.aria.ID, "\"Who's Varek?\"")
	r.say(t, store.RoleCharacter, "Odo", r.odo.ID, "\"The harbourmaster. I owe him. More than the Eel makes in a season.\"")
	first := r.scene
	st.AddEvent(ctx, w.ID, store.NewEvent{SceneID: first.ID, Kind: "summary", Importance: 6, Origin: store.OriginSummary,
		Text:      "At the Gilded Eel, Odo pointed Aria to Mira about Marrow's lost caravan by Lake Morrow, and admitted he owes the harbourmaster Varek more than the tavern earns in a season.",
		Witnesses: []string{r.aria.ID, r.odo.ID}})

	// Scene two, at the ruins with Mira: the ledger, and a miss on the strongbox.
	leaveScene(ctx, st, w.ID, first, r.odo.ID)
	leaveScene(ctx, st, w.ID, first, r.aria.ID)
	sc, _ := st.StartScene(ctx, w.ID, ruins.ID)
	r.scene = sc
	st.SetCharacterLocation(ctx, r.odo.ID, r.tavern.ID)
	st.SetCharacterLocation(ctx, r.aria.ID, ruins.ID)
	st.SetCharacterLocation(ctx, r.mira.ID, ruins.ID)
	joinScene(ctx, st, w.ID, sc, r.aria.ID)
	joinScene(ctx, st, w.ID, sc, r.mira.ID)
	r.say(t, store.RoleNarrator, "Narrator", "", "Reeds hiss against the broken pillars. The caravan's wagons lie overturned, the oxen long gone; no bodies, only boot prints leading into the water.")
	r.say(t, store.RoleCharacter, "Mira", r.mira.ID, "\"Bandits don't walk into a lake.\" *She crouches by a wheel and pulls a ledger from under it, wet at the edges.* \"Marrow's books. Someone wanted these left behind.\"")
	r.say(t, store.RolePlayer, "Aria", r.aria.ID, "*Aria flips through it.* \"Payments. To the temple. Signed A.\" *She tries the iron strongbox chained to the axle.*")
	r.say(t, store.RoleNarrator, "Narrator", "", "[🎲 Aria — force the strongbox (hard): 2 + 3 (−1) = 4, failure]\nThe lock holds; the bar snaps with a crack that carries across the water. Out on the lake, a lantern on the drowned temple's roof goes dark.")
	r.say(t, store.RoleCharacter, "Mira", r.mira.ID, "\"Someone's out there. Keep the ledger close, and keep it quiet.\" *She pockets nothing, which for her is new.*")
	r.say(t, store.RolePlayer, "Aria", r.aria.ID, "\"Then we go back before dark.\" *She tucks the ledger inside her cloak.*")

	st.AddThread(ctx, store.Thread{WorldID: w.ID, Text: "Who paid to have Marrow's caravan taken?", Note: "The ledger shows payments to the temple signed A.", LocationID: ruins.ID, OpenedIdx: 4, TouchedIdx: 4})
	st.AddThread(ctx, store.Thread{WorldID: w.ID, Text: "Odo's debt to the harbourmaster Varek", Note: "More than the Eel earns in a season; Varek's men may come for him.", LocationID: r.tavern.ID, OpenedIdx: 3, TouchedIdx: 3})
	st.AddThread(ctx, store.Thread{WorldID: w.ID, Text: "Lanterns are seen moving on the drowned temple in the lake at night", Status: store.ThreadSeed, Origin: store.ThreadFromSeed})

	st.AddArcRow(ctx, w.ID, store.NewArcRow{CharacterID: r.mira.ID, Kind: store.ArcWant, Text: "to learn whether Aria can be trusted with what the ledger proves"})
	st.AddArcRow(ctx, w.ID, store.NewArcRow{CharacterID: r.mira.ID, Kind: store.ArcChange, Text: "has started to trust Aria, against her own habit, since Aria kept the ledger secret", AboutID: r.aria.ID})
	st.AddArcRow(ctx, w.ID, store.NewArcRow{CharacterID: r.odo.ID, Kind: store.ArcWant, Text: "to pay Varek off before his men break up the Eel"})
	st.SetState(ctx, store.CharacterState{CharacterID: r.odo.ID, Mood: "anxious", Relation: "an old friend leaning on her", Closeness: 3})
	st.SetState(ctx, store.CharacterState{CharacterID: r.mira.ID, Mood: "wary", Relation: "a reluctant partner", Closeness: 1})
	st.AddSuggestion(ctx, w.ID, "person", "Varek", "the harbourmaster Odo owes money to", "")
	return r
}

// sceneScore is a judge's reading of one card.
type sceneScore struct {
	Specific int    `json:"specific"`
	Appeal   int    `json:"appeal"`
	Story    int    `json:"story"`
	Why      string `json:"why"`
	// Tone is the judge's reading of what kind of scene it is (judgeTones).
	Tone string `json:"tone"`
}

// judgeTones are the kinds of scene the judge sorts cards into, to measure variety.
var judgeTones = []string{"action", "mystery", "cozy", "romance", "comedy", "discovery", "festivity", "drama", "threat"}

// judgeCard rates a card 1-5 for being specific, appealing to play and drawn from this story.
func judgeCard(t *testing.T, r *liveRig, story string, c prompt.SceneCard) sceneScore {
	t.Helper()
	zero := 0.0
	tones := ""
	for i, k := range judgeTones {
		if i > 0 {
			tones += " | "
		}
		tones += `"\"` + k + `\""`
	}
	grammar := `root ::= "{" ws "\"why\":" ws str "," ws "\"tone\":" ws tone "," ws "\"specific\":" ws n "," ws "\"appeal\":" ws n "," ws "\"story\":" ws n ws "}"
tone ::= ` + tones + `
n ::= [1-5]
str ::= "\"" ([^"\\\n] | "\\" ["\\/bfnrt])* "\""
ws ::= [ \t\n]*`
	res, err := r.settings.llmClient().Chat(r.ctx, llm.ChatRequest{
		Messages: []llm.Message{
			{Role: llm.RoleSystem, Content: "You are a demanding editor judging a proposed opening for the next scene of a roleplay. " +
				"Rate 1-5, harshly; 3 is merely competent.\n" +
				"specific: names concrete people, objects, places and actions from this story; 1 is generic (\"a mysterious stranger\", " +
				"\"tension in the air\", \"a quiet moment\"), 5 could only belong to this story.\n" +
				"appeal: a player would be eager to play it: it opens mid-scene, gives the player a reason to care (danger, but " +
				"just as well warmth, curiosity, desire or fun) and ends on something the player wants to answer; 1 is filler " +
				"or a summary of mood.\n" +
				"story: it pulls on what the story has set up (debts, secrets, wants, consequences, rumours) rather than inventing " +
				"unrelated trouble; 1 ignores the story.\n" +
				"tone: what kind of scene it is, one of: action (a fight, chase or escape), mystery (a clue, a secret, intrigue), " +
				"cozy (warmth, rest, a meal, companionship), romance (attraction, closeness), comedy (a mishap, something absurd), " +
				"discovery (exploring, wonder, somewhere new), festivity (a crowd, a celebration, a market day), " +
				"drama (feelings between people: a confession, a quarrel, a reconciliation), threat (someone pressing, demanding " +
				"or menacing the player).\n" +
				"First give one sentence of why, then the tone, then the scores. JSON only."},
			{Role: llm.RoleUser, Content: "The story so far:\n" + story + "\n\nProposed next scene: " + c.Title + "\n" + c.Pitch},
		},
		MaxTokens: 200, Samplers: llm.Samplers{Temperature: &zero}, Grammar: grammar,
	})
	if err != nil {
		t.Fatal(err)
	}
	var s sceneScore
	if json.Unmarshal([]byte(res.Text), &s) != nil {
		t.Logf("judge: unreadable %q", res.Text)
	}
	return s
}

const hookStory = `Aria, a sellsword, took a job at the Gilded Eel: Odo the barkeep sent her to Mira the informant about
the merchant Marrow's caravan, lost by Lake Morrow, and admitted he owes the harbourmaster Varek more than the tavern
earns in a season. At the lake ruins Aria and Mira found the wagons overturned, boot prints leading into the water, and
Marrow's ledger showing payments to the temple signed "A". Aria failed to force the strongbox; the crack carried over
the water and a lantern on the drowned temple's roof went dark. Mira, unusually, kept nothing for herself. Brother
Aldric, a priest of the Temple of Varra, has not been seen in this story yet. Lanterns have been seen on the drowned
temple at night (the player has not heard this yet).`

// TestLiveSceneHooks asks for next-scene cards over hookRig's story and has a judge rate each
// one, pressing Again between runs (the hooks shown are avoided). IPG_SCENE_RUNS sets how many
// times (default 2), IPG_SCENE_HINT a wish, IPG_SCENE_MOOD a mood (a shape). It fails only on
// errors; the scores are the measure.
func TestLiveSceneHooks(t *testing.T) {
	runs := 2
	if n, err := strconv.Atoi(os.Getenv("IPG_SCENE_RUNS")); err == nil && n > 0 {
		runs = n
	}
	r := hookRig(t)
	var sum sceneScore
	n := 0
	var avoid []string
	tones := map[string]int{}
	for run := 0; run < runs; run++ {
		cards, err := suggestForTest(r, os.Getenv("IPG_SCENE_HINT"), avoid)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range cards {
			avoid = append(avoid, c.Hook.Key)
			s := judgeCard(t, r, hookStory, c)
			tones[s.Tone]++
			t.Logf("%s %s [%s%s, shape %q] at %q +%dh with %v\n    %s\n    -> %s; specific %d, appeal %d, story %d: %s",
				c.Emoji, c.Title, c.Direction, hookNote(c), c.Hook.Shape, c.Place, c.Hours, c.With, c.Pitch, s.Tone,
				s.Specific, s.Appeal, s.Story, s.Why)
			sum.Specific += s.Specific
			sum.Appeal += s.Appeal
			sum.Story += s.Story
			n++
		}
	}
	if n == 0 {
		t.Fatal("no cards")
	}
	f := func(v int) string { return fmt.Sprintf("%.2f", float64(v)/float64(n)) }
	t.Logf("MEAN over %d cards: specific %s, appeal %s, story %s", n, f(sum.Specific), f(sum.Appeal), f(sum.Story))
	t.Logf("TONES: %d kinds, %v", len(tones), tones)
}

// suggestForTest and hookNote are the call under measure, kept apart so the test outlives a
// change of signature.
func suggestForTest(r *liveRig, hint string, avoid []string) ([]prompt.SceneCard, error) {
	return r.chat.SuggestScenes(r.ctx, r.w.ID, SceneRequest{Hint: hint, Avoid: avoid, Mood: os.Getenv("IPG_SCENE_MOOD")})
}

func hookNote(c prompt.SceneCard) string {
	if c.Hook.Label == "" {
		return ""
	}
	return ": " + c.Hook.Label
}
