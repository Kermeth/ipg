// Package inspire rolls ingredients for a new character from built-in tables: a role, a
// want, a flaw, a quirk, a secret and a voice. It needs no model, so it works with the model
// server off; the rolled rows become part of the idea a character is invented from.
//
// The English text here is what the model reads. The screen shows each row from the
// frontend catalogs (inspire.<table>.<row>), so rows go by index; internal/i18n checks every
// row has a key in every catalog. Keep rows short and setting-neutral, and append rather
// than reorder (an index is what the screen sends back for a locked row).
package inspire

import "math/rand/v2"

// Table is one list of ingredients. Label is how the prompt introduces a row of it.
type Table struct {
	ID    string
	Label string
	Rows  []string
}

// Trait is one rolled row.
type Trait struct {
	Table string `json:"table"`
	Row   int    `json:"row"`
	Text  string `json:"text"`
}

// Prompt is the trait in plain words for the model: "wants: to be forgiven".
func (t Trait) Prompt() string {
	for _, tb := range Tables {
		if tb.ID == t.Table {
			return tb.Label + ": " + t.Text
		}
	}
	return t.Text
}

// Tables are the built-in ingredients, in the order the screen shows them.
var Tables = []Table{
	{ID: "role", Label: "role", Rows: []string{
		"a disgraced soldier",
		"a travelling merchant",
		"a temple acolyte",
		"a smuggler",
		"a court scribe",
		"a healer with no licence",
		"a hunter of beasts",
		"a failed noble heir",
		"a street performer",
		"a retired spy",
		"an innkeeper",
		"a scholar of forbidden things",
		"a bounty hunter",
		"a guild artisan",
		"a ship's navigator",
		"a gravedigger",
		"a wandering duellist",
		"a fortune teller",
		"a household servant",
		"a runaway apprentice",
	}},
	{ID: "want", Label: "wants", Rows: []string{
		"to be forgiven for one terrible thing",
		"to pay off a debt that keeps growing",
		"to find a sibling who vanished",
		"to be taken seriously",
		"to buy back the family home",
		"revenge on someone who seems untouchable",
		"to leave this place for good",
		"to protect someone who doesn't want protecting",
		"to prove a rumour true",
		"a quiet life, which keeps escaping them",
		"to be remembered after they are gone",
		"to win back a lost love",
		"to master something nobody will teach them",
		"to keep a promise made to the dead",
		"power over the people who once mocked them",
		"to know who their real parents were",
		"to earn a place in a closed circle",
		"to undo a mistake before it is discovered",
		"to see the world beyond the maps",
		"to make one person proud",
	}},
	{ID: "flaw", Label: "flaw", Rows: []string{
		"cannot refuse a dare",
		"trusts the wrong people",
		"lies when the truth would do",
		"holds grudges for years",
		"is reckless when afraid",
		"needs to be liked",
		"gambles everything away",
		"is too proud to ask for help",
		"drinks to forget",
		"is jealous of anyone close to them",
		"cannot keep a secret",
		"takes everything literally",
		"freezes when someone shouts",
		"believes every omen",
		"is cruel when cornered",
		"never finishes what they start",
		"is greedy for small comforts",
		"cannot bear silence",
		"thinks they are always right",
		"runs from commitment",
	}},
	{ID: "quirk", Label: "quirk", Rows: []string{
		"collects small useless keys",
		"hums when nervous",
		"names every animal they meet",
		"counts things under their breath",
		"always sits facing the door",
		"keeps a journal of other people's sins",
		"eats only one kind of food",
		"talks to the dead as if they are listening",
		"never says goodbye",
		"carries a lucky charm everywhere",
		"sketches people without asking",
		"cracks their knuckles before lying",
		"quotes a book nobody else has read",
		"refuses to sleep indoors",
		"tells the same joke wrong every time",
		"touches wood after every boast",
		"keeps their hands always busy",
		"laughs at the wrong moments",
		"is unfailingly polite to enemies",
		"gives everyone a nickname",
	}},
	{ID: "secret", Label: "secret", Rows: []string{
		"is not who they claim to be",
		"once killed someone and was never caught",
		"informs for a powerful patron",
		"is slowly losing their memory",
		"stole what everyone thinks they earned",
		"is in love with someone forbidden",
		"has a child nobody knows about",
		"owes their life to a monster",
		"sold out a friend",
		"has a price on their head elsewhere",
		"cannot actually read",
		"is heir to something they want no part of",
		"made a bargain that is coming due",
		"started the fire everyone blames on others",
		"knows where something valuable is hidden",
		"is being blackmailed",
		"was raised by the enemy",
		"is dying and tells no one",
		"faked their own death once",
		"hears a voice nobody else can",
	}},
	{ID: "voice", Label: "talks", Rows: []string{
		"in short, clipped sentences",
		"in flowery, old-fashioned speech",
		"with endless questions",
		"in proverbs and sayings",
		"loudly, as if across a field",
		"softly, so people lean in",
		"with dry, deadpan humour",
		"in a rush, tripping over words",
		"with a thick regional accent",
		"formally, even with friends",
		"in teasing, playful jabs",
		"bluntly, with no tact at all",
		"in riddles when cornered",
		"slowly, weighing every word",
		"with constant swearing",
		"warmly, using pet names",
		"in a nervous stammer",
		"like a storyteller, always performing",
		"with sharp sarcasm",
		"barely at all, letting silences answer",
	}},
}

// Roll rolls every table, keeping the rows locked by table id. A locked index out of range
// is rolled like the rest.
func Roll(locked map[string]int, r *rand.Rand) []Trait {
	out := make([]Trait, 0, len(Tables))
	for _, tb := range Tables {
		i, ok := locked[tb.ID]
		if !ok || i < 0 || i >= len(tb.Rows) {
			i = r.IntN(len(tb.Rows))
		}
		out = append(out, Trait{Table: tb.ID, Row: i, Text: tb.Rows[i]})
	}
	return out
}

// Resolve turns the screen's chosen rows back into traits, dropping unknown tables and rows:
// the prompt never reads text the screen sent.
func Resolve(rows map[string]int) []Trait {
	var out []Trait
	for _, tb := range Tables {
		if i, ok := rows[tb.ID]; ok && i >= 0 && i < len(tb.Rows) {
			out = append(out, Trait{Table: tb.ID, Row: i, Text: tb.Rows[i]})
		}
	}
	return out
}
