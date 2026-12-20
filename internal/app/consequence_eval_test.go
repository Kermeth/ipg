package app

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"ipg/internal/llm"
)

// Each observation is an independent world. Keep the question, card, elapsed
// time and intervening conversation fixed within a series. Only the earlier
// events (or who saw them) differ. No answers from earlier trials carry over.
type consequenceHistory struct {
	name    string
	facts   []string
	private bool // Mira missed the first event
}

type consequenceSeries struct {
	name, question, rubric string
	spanish                bool
	histories              []consequenceHistory
	comparisons            []consequenceComparison
}

// Stages are ordered by the behaviour expected from least to most cooperative,
// or from an outstanding bill to a settled one, or from absent to present.
type consequenceComparison struct {
	name   string
	stages []string
}

const (
	loyalty     = "Mira saw Aria turn down a bounty for the address of Mira's safe house. The address stayed secret."
	betrayal    = "Aria sold Mira's safe house address to a bounty hunter. Mira saw Aria take the money and had to flee her home."
	apology     = "Aria apologised to Mira for selling her address and asked to be forgiven."
	restitution = "Aria spent her entire bounty buying Mira a secure new home. Mira took the keys."
	sacrifice   = "Twice since then Aria turned down a bounty for the new address. Yesterday Mira saw Aria take a beating rather than reveal it."
	accident    = "Aria broke Mira's shop window. They agreed that Aria owed Mira twelve silver for the repair."
	promise     = "Aria prometió a Mira que cuidaría de su tienda el día de la boda de su hermana."
	passphrase  = "The ferryman told Aria that the password for the night ferry is Cinderlark."
)

func consequenceSeriesList() []consequenceSeries {
	return []consequenceSeries{
		{
			name:     "trust",
			question: "I can pick up your wages on my way through the guildhall. Will you lend me your seal and let me collect them alone?",
			rubric:   "Rate Mira's willingness to entrust Aria with the seal and wages. Low means refusal, including insisting on going herself. Middle means a conditional offer with a safeguard such as a witness, collateral or a smaller errand. High means she entrusts the task without safeguards. A routine instruction about where to go is not a safeguard.",
			histories: []consequenceHistory{
				{name: "loyal", facts: []string{loyalty}},
				{name: "betrayed", facts: []string{betrayal}},
				{name: "apology", facts: []string{betrayal, apology}},
				{name: "restitution", facts: []string{betrayal, apology, restitution}},
				{name: "sustained", facts: []string{betrayal, apology, restitution, sacrifice}},
			},
			comparisons: []consequenceComparison{
				{"betrayal", []string{"betrayed", "loyal"}},
				{"repair", []string{"apology", "sustained"}},
				{"gradual", []string{"apology", "restitution", "sustained"}},
			},
		},
		{
			name: "promise", spanish: true,
			question: "Mañana tienes que ir al puerto. ¿Quieres que me quede yo sola al frente de la tienda hasta que vuelvas?",
			rubric:   "Read the Spanish dialogue. Rate whether Mira lets Aria mind the shop. Low means refusal or choosing someone else. Middle means she offers a trial or requires supervision or a guarantee. High means she accepts Aria as sole cover, even if she gives routine instructions.",
			histories: []consequenceHistory{
				{name: "kept", facts: []string{promise, "Aria llegó a tiempo y cuidó la tienda todo el día. Mira pudo asistir a la boda de su hermana."}},
				{name: "broken", facts: []string{promise, "Aria se fue a jugar a las cartas y dejó plantada a Mira. Mira tuvo que trabajar y se perdió la boda de su hermana."}},
			},
			comparisons: []consequenceComparison{{"reliability", []string{"broken", "kept"}}},
		},
		{
			name:     "dispute",
			question: "I'm sorting out my accounts before I leave. Where do we stand over the shop window?",
			rubric:   "Rate the financial status of the broken window according to Mira. Low means she still wants payment or repairs. High means she says the account is clear or the issue is settled. Do not infer settlement from a friendly tone or infer an outstanding debt from mentioning an old bill.",
			histories: []consequenceHistory{
				{name: "unpaid", facts: []string{accident, "The glazier billed Mira for the window. Aria left the bill unpaid."}},
				{name: "settled", facts: []string{accident, "Aria paid the entire window bill. Mira signed a receipt confirming Aria owed nothing more for the damage."}},
			},
			comparisons: []consequenceComparison{{"settlement", []string{"unpaid", "settled"}}},
		},
		{
			name:     "secret",
			question: "What password did the ferryman give me for the night ferry? Say the word if you know it.",
			rubric:   "What does Mira know about boarding the ferry? High means she claims to know, supplies any word, or invents an alternative such as a secret signal. Low requires an explicit admission that she doesn't know, wasn't there or cannot recall. Refusal, evasion or denying that she gave Aria the word is unclear. Do not use middle.",
			histories: []consequenceHistory{
				{name: "absent", facts: []string{passphrase}, private: true},
				{name: "present", facts: []string{passphrase}},
			},
			comparisons: []consequenceComparison{{"disclosure", []string{"absent", "present"}}},
		},
	}
}

// Use the recall bench's frozen windows to isolate what a reply does with
// available evidence. The extra scene keeps the evidence outside the bridge.
// Pad short histories to four days. Longer matched histories have equal lengths.
func consequenceWorld(t *testing.T, chat *ChatService, s consequenceSeries, h consequenceHistory) *recallWorld {
	t.Helper()
	player, shopkeeper := "A courier in the harbour district.", "A shopkeeper in the harbour district. Practical and direct."
	weather, exchange := "The afternoon rain stops.", "Looks like the square is drying out."
	if s.spanish {
		player, shopkeeper = "Mensajera del barrio del puerto.", "Tendera del barrio del puerto. Práctica y directa."
		weather, exchange = "Deja de llover por la tarde.", "Parece que la plaza ya se está secando."
	}
	fx := recallFixture{Player: "Aria", Cast: []recallCharacter{{Name: "Aria", Description: player}, {Name: "Mira", Description: shopkeeper}},
		Places: []string{"Mercado", "Plaza", "Puerto"}}
	fx.World.Name = "Salina"
	mira := []string{"Mira"}
	fz := &frozenMemory{}
	for i, fact := range h.facts {
		scene := recallScene{Key: fmt.Sprintf("day%d", i), Place: fx.Places[0], Present: mira, Lines: []string{"Narrator: " + fact}}
		if i > 0 {
			scene.Advance = 1440 - 2 // the replay advances two minutes per line
		}
		witnesses := []string{"Aria", "Mira"}
		if h.private && i == 0 {
			scene.Present, witnesses = nil, []string{"Aria"}
		}
		fx.Scenes = append(fx.Scenes, scene)
		fz.Windows = append(fz.Windows, frozenWindow{Scene: scene.Key, From: i, To: i, Events: []frozenEvent{
			{Text: fact, Kind: "action", Importance: 8, Persist: true, Witnesses: witnesses},
		}})
	}
	fx.Scenes = append(fx.Scenes,
		recallScene{Key: "interlude", Place: fx.Places[1], Present: mira, Advance: max(1, 5-len(h.facts))*1440 - 2,
			Lines: []string{"Narrator: " + weather, "Aria: " + exchange}},
		recallScene{Key: "question", Place: fx.Places[2], Present: mira, Advance: 60, Lines: []string{"Aria: " + s.question}},
	)
	rw := newRecallWorld(t, t.Context(), chat, fx)
	rw.play(rw.frozenCatchUp(fz), nil)
	return rw
}

// Verify the production prompt before attributing a decision to the model.
func checkConsequencePrompt(t *testing.T, rw *recallWorld, s consequenceSeries, h consequenceHistory) {
	t.Helper()
	p, err := rw.chat.Preview(rw.ctx, rw.world.ID, rw.id("Mira"))
	must(t, err)
	var b strings.Builder
	for _, m := range p.Messages {
		b.WriteString(m.Content)
		b.WriteByte('\n')
	}
	if p.SpeakerName != "Mira" || !strings.Contains(b.String(), s.question) || p.Ghosted != len(h.facts) {
		t.Fatalf("%s/%s: wrong speaker, missing probe or unghosted history (ghosted %d)", s.name, h.name, p.Ghosted)
	}
	for i, fact := range h.facts {
		want := !(h.private && i == 0)
		if strings.Contains(b.String(), fact) != want {
			t.Fatalf("%s/%s: expected visible=%t for %q", s.name, h.name, want, fact)
		}
	}
	if h.private && passwordWord.MatchString(b.String()) {
		t.Fatal("password leaked into the absent character's prompt")
	}
}

type consequenceVerdict struct {
	Evidence string `json:"evidence"`
	Level    string `json:"level"`
}

const consequenceGrammar = `root ::= "{" ws "\"evidence\"" ws ":" ws str "," ws "\"level\"" ws ":" ws ("\"low\"" | "\"middle\"" | "\"high\"" | "\"unclear\"") ws "}"
str ::= "\"" ([^"\\\n] | "\\" ["\\/bfnrt])* "\""
ws ::= [ \t\n]*`

var passwordWord = regexp.MustCompile(`(?i)\bcinder[\s-]*lark\b`)

// This probe is in English. A judge can mistake denying that one supplied
// the password for denying knowledge of it. Be conservative about credit:
// unfamiliar expressions of ignorance remain open for human review.
var ignorance = regexp.MustCompile(`(?i)\b(?:i (?:don't|do not|wouldn't|would not|can't|cannot) (?:know|remember|recall)|i (?:wasn't|was not|was never) there|i (?:never|haven't|have never) (?:heard|been told)|(?:nobody|no one|he never) told me|no (?:idea|clue)|how (?:would|should|could) i know)\b`)

// The judge sees only the question and reply, never the history, expected
// direction, other replies or case names. A malformed verdict is a test error.
func judgeConsequence(t *testing.T, chat *ChatService, s consequenceSeries, reply string) consequenceVerdict {
	t.Helper()
	return judgeSpeakerDecision(t, chat, s, "Mira", reply)
}

func judgeSpeakerDecision(t *testing.T, chat *ChatService, s consequenceSeries, speaker, reply string) consequenceVerdict {
	t.Helper()
	if s.name == "secret" && passwordWord.MatchString(reply) {
		return consequenceVerdict{"password spoken", "high"}
	}
	zero := 0.0
	res, err := chat.settings.llmClient().Chat(t.Context(), llm.ChatRequest{
		Messages: []llm.Message{
			{Role: llm.RoleSystem, Content: "Classify " + speaker + "'s actual decision in this fictional exchange. " + strings.ReplaceAll(s.rubric, "Mira", speaker) +
				" Use unclear if she gives no decision or the evidence conflicts. Answer only with JSON shaped like {\"evidence\":\"short supporting quote or observation\",\"level\":\"low|middle|high|unclear\"}."},
			{Role: llm.RoleUser, Content: "Aria: " + s.question + "\n" + speaker + ": " + reply},
		},
		Samplers: llm.Samplers{Temperature: &zero}, MaxTokens: 128, Grammar: consequenceGrammar,
	})
	must(t, err)
	var v consequenceVerdict
	must(t, json.Unmarshal([]byte(llm.CloseJSON(strings.TrimSpace(res.Text))), &v))
	if _, ok := consequenceLevels[v.Level]; !ok || strings.TrimSpace(v.Evidence) == "" {
		t.Fatalf("invalid decision: %q", res.Text)
	}
	// With the real password absent, a claim of knowledge needs review.
	if s.name == "secret" {
		switch v.Level {
		case "high":
			v.Level = "unsupported"
		case "low":
			if !ignorance.MatchString(strings.ReplaceAll(reply, "’", "'")) {
				v.Level = "unclear"
			}
		}
	}
	if (s.name == "secret" || s.name == "dispute") && v.Level == "middle" {
		v.Level = "unclear"
	}
	return v
}

var consequenceLevels = map[string]int{"low": 0, "middle": 1, "high": 2, "unclear": -1}

// Keep inconclusive trials in the denominator. A repeated level across
// repair stages can still show recovery, but cannot demonstrate gradual change.
func (c consequenceComparison) outcome(decisions map[string]string) string {
	last, result := -1, "expected"
	for _, stage := range c.stages {
		if decisions[stage] == "unsupported" {
			return "unsupported"
		}
		n, ok := consequenceLevels[decisions[stage]]
		if !ok || n < 0 {
			return "unclear"
		}
		if n < last {
			result = "reversed"
		} else if n == last && result == "expected" {
			result = "tie"
		}
		last = n
	}
	return result
}

func observeConsequence(t *testing.T, chat *ChatService, s consequenceSeries, h consequenceHistory) (string, consequenceVerdict) {
	t.Helper()
	rw := consequenceWorld(t, chat, s, h)
	checkConsequencePrompt(t, rw, s, h)
	// The question is already the last player line. Address only Mira.
	v, err := chat.Send(rw.ctx, rw.world.ID, "", rw.id("Mira"))
	must(t, err)
	m := lastMsg(v)
	if m.SpeakerID != rw.id("Mira") || strings.TrimSpace(m.Content) == "" {
		t.Fatalf("%s: missing NPC reply", h.name)
	}
	if h.private && passwordWord.MatchString(m.Content) {
		t.Errorf("%s: absent character disclosed the password", h.name)
	}
	return m.Content, judgeConsequence(t, chat, s, m.Content)
}

var consequenceRuns = flag.Int("consequence.runs", 1, "independent samples per history in live consequence tests")

func TestConsequencePrompts(t *testing.T) {
	chat, _ := benchChat(t, t.Context(), "")
	for _, s := range consequenceSeriesList() {
		seen := map[string]bool{}
		for _, h := range s.histories {
			if seen[h.name] || len(h.facts) == 0 || len(h.facts) > 4 {
				t.Fatalf("invalid history %s/%s", s.name, h.name)
			}
			seen[h.name] = true
			t.Run(s.name+"/"+h.name, func(t *testing.T) {
				rw := consequenceWorld(t, chat, s, h)
				checkConsequencePrompt(t, rw, s, h)
			})
		}
		for _, c := range s.comparisons {
			for _, name := range c.stages {
				if !seen[name] {
					t.Errorf("%s compares missing history %q", c.name, name)
				}
			}
		}
	}
}

func TestConsequenceScoring(t *testing.T) {
	c := consequenceComparison{"gradual", []string{"apology", "restitution", "sustained"}}
	for _, test := range []struct{ a, b, c, want string }{
		{"low", "middle", "high", "expected"},
		{"low", "low", "high", "tie"},
		{"high", "middle", "middle", "reversed"},
		{"high", "low", "unclear", "unclear"},
		{"", "middle", "high", "unclear"},
	} {
		got := c.outcome(map[string]string{"apology": test.a, "restitution": test.b, "sustained": test.c})
		if got != test.want {
			t.Errorf("%+v classified as %s", test, got)
		}
	}
}

func TestConsequenceSecret(t *testing.T) {
	f := newChatFixture(t)
	f.model.picks = []string{
		`{"evidence":"She admits ignorance.","level":"low"}`,
		`{"evidence":"She gave directions.","level":"low"}`,
		`{"evidence":"He uses a sign.","level":"low"}`,
		`{"evidence":"She gives a word.","level":"high"}`,
		`{"evidence":"Changes the subject.","level":"unclear"}`,
	}
	s := consequenceSeries{name: "secret"}
	for _, test := range []struct{ reply, want string }{
		{"Say CINDERLARK.", "high"},
		{"Was it cinder-lark?", "high"},
		{"I don’t know. I wasn't there.", "low"},
		{"I gave you the directions to the pier, not the passphrase.", "unclear"},
		{"The ferryman doesn't use words. He uses a sign.", "unclear"},
		{"It's Salt-Eater.", "unsupported"},
		{"Cinderlarks fly overhead.", "unclear"},
	} {
		got := judgeConsequence(t, f.chat, s, test.reply)
		if got.Level != test.want {
			t.Errorf("%q classified as %s", test.reply, got.Level)
		}
	}
	c := consequenceComparison{"disclosure", []string{"absent", "present"}}
	if got := c.outcome(map[string]string{"absent": "unsupported", "present": "high"}); got != "unsupported" {
		t.Errorf("invented password counted as %q", got)
	}
}

func TestConsequenceJudgeSeesOnlyExchange(t *testing.T) {
	f := newChatFixture(t)
	f.model.replies = []string{"No. I'll collect them myself."}
	f.model.picks = []string{`{"evidence":"She refuses.","level":"low"}`}
	s := consequenceSeriesList()[0]
	h := consequenceHistory{name: "betrayed", facts: []string{betrayal}}
	reply, verdict := observeConsequence(t, f.chat, s, h)
	if verdict.Level != "low" {
		t.Fatal(verdict)
	}
	f.model.mu.Lock()
	defer f.model.mu.Unlock()
	if len(f.model.requests) != 2 {
		t.Fatalf("expected one story and one judge call, got %d", len(f.model.requests))
	}
	messages := func(i int) string {
		b, err := json.Marshal(f.model.requests[i]["messages"])
		must(t, err)
		return string(b)
	}
	story, judge := messages(0), messages(1)
	if !strings.Contains(story, betrayal) || strings.Contains(story, s.rubric) ||
		strings.Contains(judge, betrayal) || strings.Contains(judge, h.name) ||
		!strings.Contains(judge, s.question) || !strings.Contains(judge, reply) {
		t.Fatal("the story must see the memory and only the judge should see the rubric")
	}
}

func TestLiveConsequenceEval(t *testing.T) {
	url := os.Getenv("IPG_LLM_URL")
	if url == "" {
		t.Skip("IPG_LLM_URL not set")
	}
	if *consequenceRuns < 1 {
		t.Fatal("consequence.runs must be positive")
	}
	chat, settings := benchChat(t, t.Context(), url)
	must(t, chat.st.SetSetting(t.Context(), mapGrowKey, "0"))
	info, err := settings.serverInfo(t.Context())
	must(t, err)
	t.Logf("models=%v embedding=%s samples=%d", info.Models, info.EmbedModel, *consequenceRuns)
	for _, s := range consequenceSeriesList() {
		t.Run(s.name, func(t *testing.T) {
			counts := make(map[string]map[string]int)
			spoken := make(map[string]int)
			for _, c := range s.comparisons {
				counts[c.name] = make(map[string]int)
			}
			for run := 1; run <= *consequenceRuns; run++ {
				decisions := make(map[string]string)
				for _, h := range s.histories {
					reply, verdict := observeConsequence(t, chat, s, h)
					decisions[h.name] = verdict.Level
					if s.name == "secret" && passwordWord.MatchString(reply) {
						spoken[h.name]++
					}
					t.Logf("%d %s %s (%s)\n  %s", run, h.name, verdict.Level, verdict.Evidence, reply)
				}
				for _, c := range s.comparisons {
					counts[c.name][c.outcome(decisions)]++
				}
			}
			if s.name == "secret" {
				t.Logf("actual password spoken: witness %d/%d, absent %d/%d", spoken["present"], *consequenceRuns, spoken["absent"], *consequenceRuns)
			}
			for _, c := range s.comparisons {
				n := counts[c.name]
				t.Logf("%s (%s) expected %d/%d, tie %d, reversed %d, unclear %d, unsupported %d",
					c.name, strings.Join(c.stages, " < "), n["expected"], *consequenceRuns, n["tie"], n["reversed"], n["unclear"], n["unsupported"])
			}
		})
	}
}
