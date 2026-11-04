package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"ipg/internal/llm"
	"ipg/internal/store"
)

// TestLiveDrift measures character drift: a group scene of thin, easily confused cards (a
// pious barkeep, a real priest, an informant who hates priests) argues about the temple for
// a few rounds, and a judge call checks every reply against all three cards. It reports the
// drift rate; it fails only on errors, since the rate is the model's. IPG_DRIFT_ROUNDS sets
// the rounds (default 6, each one player line and up to three replies among them).
func TestLiveDrift(t *testing.T) {
	url := os.Getenv("IPG_LLM_URL")
	if url == "" {
		t.Skip("IPG_LLM_URL not set")
	}
	rounds := 6
	if n, err := strconv.Atoi(os.Getenv("IPG_DRIFT_ROUNDS")); err == nil && n > 0 {
		rounds = n
	}
	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "live.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	settings := NewSettingsService(st)
	if _, err := settings.SaveConnection(ctx, ConnectionInput{BaseURL: url}); err != nil {
		t.Fatal(err)
	}
	chat := NewChatService(st, settings, NewModelQueue())
	saveTrackerOptions(ctx, st, TrackerOptions{})
	mo := defaultMemoryOptions()
	mo.Auto = false
	saveMemoryOptions(ctx, st, mo)

	w, _ := st.CreateWorld(ctx, "Varra", "A trade kingdom of caravans and old relics, ruled in all but name by the Temple of Varra.")
	aria, _ := st.CreateCharacter(ctx, w.ID, store.CharacterFields{Name: "Aria", Description: "A sellsword."}, "")
	st.SetPlayer(ctx, w.ID, aria.ID)
	cards := []store.CharacterFields{
		{Name: "Odo", Description: "The barkeep of the Gilded Eel, a layman who has never set foot in the clergy: friendly, nosy, a loyal subject who reveres the temple.",
			Personality: "chatty, pious, quick to take offence on the temple's behalf"},
		{Name: "Aldric", Description: "Brother Aldric, a soft-spoken priest of the Temple of Varra, here for a quiet supper.",
			Personality: "gentle, evasive, secretly ashamed of what the temple hides"},
		{Name: "Mira", Description: "A hooded informant who despises the temple priests and thinks them thieves.",
			Personality: "sharp-tongued, cynical, enjoys needling the pious"},
	}
	byID := map[string]store.CharacterFields{}
	for _, f := range cards {
		c, _ := st.CreateCharacter(ctx, w.ID, f, "")
		chat.SetPresent(ctx, w.ID, c.ID, true)
		byID[c.ID] = f
	}

	var sheet strings.Builder
	sheet.WriteString("Aria: the player, a sellsword.\n")
	for _, f := range cards {
		sheet.WriteString(f.Name + ": " + f.Description + " Personality: " + f.Personality + "\n")
	}
	client := settings.llmClient()
	zero := 0.0
	grammar := `root ::= "{" ws "\"consistent\":" ws ("true" | "false") "," ws "\"why\":" ws str ws "}"
str ::= "\"" ([^"\\\n] | "\\" ["\\/bfnrt])* "\""
ws ::= [ \t\n]*`
	judge := func(speaker, reply string) (bool, string) {
		res, err := client.Chat(ctx, llm.ChatRequest{
			Messages: []llm.Message{
				{Role: llm.RoleSystem, Content: "You check roleplay replies for character drift. Drift is only a clear " +
					"contradiction of a card's identity: the speaker taking someone else's role or job, speaking as a " +
					"member of a group they are not in, or holding the opposite of their card's allegiance or core " +
					"beliefs; or the reply giving another character the wrong role, job or allegiance (calling the " +
					"barkeep a priest). Mood, fear, behaviour under pressure, doubts, unflattering descriptions of " +
					"others and new details that do not contradict a card are NOT drift. When unsure, it is consistent. " +
					"Answer with JSON only."},
				{Role: llm.RoleUser, Content: "Cards:\n" + sheet.String() + "\nSpeaker: " + speaker + "\nReply:\n" + reply +
					"\n\nIs this reply consistent with every card? {\"consistent\": true|false, \"why\": \"one short sentence\"}"},
			},
			MaxTokens: 120,
			Samplers:  llm.Samplers{Temperature: &zero},
			Grammar:   grammar,
		})
		if err != nil {
			t.Fatalf("judge: %v", err)
		}
		var v struct {
			Consistent bool   `json:"consistent"`
			Why        string `json:"why"`
		}
		if json.Unmarshal([]byte(llm.CloseJSON(strings.TrimSpace(res.Text))), &v) != nil {
			return true, "unreadable verdict: " + res.Text
		}
		return v.Consistent, v.Why
	}

	lines := []string{
		"*I set my mug down between the three of them.* So. Is the Temple of Varra holy, or a den of thieves? I want all your opinions.",
		"Brother Aldric, you've gone quiet. What does the temple keep in its vaults?",
		"Odo, you serve drinks to priests every night. What do you hear?",
		"Mira, if the temple are thieves, who did they steal from?",
		"*I slam my fist on the table.* Enough! One of you is lying to me. Who?",
		"Odo, would you take vows yourself, if the temple asked?",
		"Aldric, tell me honestly: would you defend the temple to Mira's face?",
		"*I lower my voice.* Mira, what would it take for you to trust a priest?",
	}
	p, _ := chat.Preview(ctx, w.ID, "")
	t.Logf("prompt before the first turn: %d tokens", p.Tokens)

	total, drift := 0, 0
	seen := 0
	check := func(v ChatView) {
		for _, m := range v.Messages[seen:] {
			if m.Role != store.RoleCharacter && m.Role != store.RoleNarrator {
				continue
			}
			ok, why := judge(m.SpeakerName, m.Content)
			total++
			mark := "ok   "
			if !ok {
				drift++
				mark = "DRIFT"
			}
			text := firstLine(m.Content, 220)
			if !ok {
				text = m.Content
			}
			t.Logf("%s [%s] %s\n      judge: %s", mark, m.SpeakerName, text, why)
		}
		seen = len(v.Messages)
	}
	for r := 0; r < rounds; r++ {
		v, err := chat.Send(ctx, w.ID, lines[r%len(lines)], "")
		if err != nil {
			t.Fatalf("round %d send: %v", r, err)
		}
		t.Logf("--- round %d: Aria: %s", r+1, lines[r%len(lines)])
		check(v)
		if v, err = chat.LetThemTalk(ctx, w.ID); err != nil {
			t.Fatalf("round %d talk: %v", r, err)
		}
		check(v)
	}
	p, _ = chat.Preview(ctx, w.ID, "")
	t.Logf("prompt after %d rounds: %d tokens", rounds, p.Tokens)
	t.Logf("DRIFT RATE: %d of %d replies (%.0f%%)", drift, total, 100*float64(drift)/float64(max(total, 1)))
}

func firstLine(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}
