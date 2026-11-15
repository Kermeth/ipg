// Package inspire rolls ingredients for a new character from built-in tables: a role, a
// want, a flaw, a quirk, a secret and a voice. It needs no model, so it works with the model
// server off; the rolled rows become part of the idea a character is invented from.
//
// Rows fit a world's setting: a row with no settings fits any world, others only the ones
// named (a temple acolyte is fantasy, a rideshare driver modern). Rolling for a setting draws
// from the rows that fit it; rolling for no setting draws from the rows that fit any.
//
// The English text here is what the model reads. The screen shows each row from the
// frontend catalogs (inspire.<table>.<row>), so rows go by index; internal/i18n checks every
// row has a key in every catalog. Keep rows short, and append rather than reorder or delete
// (an index is what the screen sends back for a locked row).
package inspire

import (
	"math/rand/v2"
	"slices"
	"strings"
	"unicode"
)

// Settings a row may be limited to.
const (
	Fantasy = "fantasy"
	Modern  = "modern"
	SciFi   = "scifi"
)

// Settings lists them, in the order the screen offers them.
var Settings = []string{Fantasy, Modern, SciFi}

// Row is one ingredient. In names the settings it fits; empty fits any.
type Row struct {
	Text string
	In   []string
}

// Fits says the row belongs in a world of that setting ("" for none chosen: only rows that fit
// any world).
func (r Row) Fits(setting string) bool {
	return len(r.In) == 0 || (setting != "" && slices.Contains(r.In, setting))
}

// Table is one list of ingredients. Label is how the prompt introduces a row of it.
type Table struct {
	ID    string
	Label string
	Rows  []Row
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

// all and in build rows tersely: a row for any world, or for the settings named.
func all(text string) Row             { return Row{Text: text} }
func in(text string, s ...string) Row { return Row{Text: text, In: s} }

// Tables are the built-in ingredients, in the order the screen shows them.
var Tables = []Table{
	{ID: "role", Label: "role", Rows: []Row{
		all("a disgraced soldier"),
		in("a travelling merchant", Fantasy, SciFi),
		in("a temple acolyte", Fantasy),
		all("a smuggler"),
		in("a court scribe", Fantasy),
		all("a healer with no licence"),
		in("a hunter of beasts", Fantasy, SciFi),
		in("a failed noble heir", Fantasy, SciFi),
		all("a street performer"),
		all("a retired spy"),
		in("an innkeeper", Fantasy),
		in("a scholar of forbidden things", Fantasy),
		in("a bounty hunter", Fantasy, SciFi),
		in("a guild artisan", Fantasy),
		in("a ship's navigator", Fantasy, SciFi),
		all("a gravedigger"),
		in("a wandering duellist", Fantasy),
		all("a fortune teller"),
		in("a household servant", Fantasy),
		in("a runaway apprentice", Fantasy),
		// Modern.
		in("a night-shift nurse", Modern),
		in("a burned-out detective", Modern),
		in("a food truck owner", Modern),
		in("a struggling musician", Modern),
		in("a corporate lawyer", Modern),
		in("a tattoo artist", Modern),
		in("a rideshare driver", Modern),
		in("a high school teacher", Modern),
		in("a social media influencer", Modern),
		in("a car mechanic", Modern),
		in("a paramedic", Modern),
		in("a bartender", Modern, SciFi),
		in("an investigative journalist", Modern, SciFi),
		in("a programmer", Modern),
		// Science fiction.
		in("a starship mechanic", SciFi),
		in("a colony doctor", SciFi),
		in("a cargo pilot", SciFi),
		in("a corporate security officer", SciFi, Modern),
		in("a terraforming engineer", SciFi),
		in("a data broker", SciFi),
		in("a xenobiologist", SciFi),
		in("an orbital station cook", SciFi),
		in("a cyborg mercenary", SciFi),
		in("a black-market hacker", SciFi, Modern),
		in("a deserter from the fleet", SciFi),
		in("an android who wants to be human", SciFi),
		// Any world.
		all("a thief"),
		all("a con artist"),
		all("a bodyguard"),
		all("a cook"),
		all("a gambler"),
		all("a fisher"),
	}},
	{ID: "want", Label: "wants", Rows: []Row{
		all("to be forgiven for one terrible thing"),
		all("to pay off a debt that keeps growing"),
		all("to find a sibling who vanished"),
		all("to be taken seriously"),
		all("to buy back the family home"),
		all("revenge on someone who seems untouchable"),
		all("to leave this place for good"),
		all("to protect someone who doesn't want protecting"),
		all("to prove a rumour true"),
		all("a quiet life, which keeps escaping them"),
		all("to be remembered after they are gone"),
		all("to win back a lost love"),
		all("to master something nobody will teach them"),
		all("to keep a promise made to the dead"),
		all("power over the people who once mocked them"),
		all("to know who their real parents were"),
		all("to earn a place in a closed circle"),
		all("to undo a mistake before it is discovered"),
		in("to see the world beyond the maps", Fantasy, SciFi),
		all("to make one person proud"),
		// Setting-bound.
		in("to go viral for something that matters", Modern),
		in("to get out of a job that is slowly killing them", Modern),
		in("a ticket off this planet", SciFi),
		in("to find out what really happened to the colony", SciFi),
	}},
	{ID: "flaw", Label: "flaw", Rows: []Row{
		all("cannot refuse a dare"),
		all("trusts the wrong people"),
		all("lies when the truth would do"),
		all("holds grudges for years"),
		all("is reckless when afraid"),
		all("needs to be liked"),
		all("gambles everything away"),
		all("is too proud to ask for help"),
		all("drinks to forget"),
		all("is jealous of anyone close to them"),
		all("cannot keep a secret"),
		all("takes everything literally"),
		all("freezes when someone shouts"),
		all("believes every omen"),
		all("is cruel when cornered"),
		all("never finishes what they start"),
		all("is greedy for small comforts"),
		all("cannot bear silence"),
		all("thinks they are always right"),
		all("runs from commitment"),
	}},
	{ID: "quirk", Label: "quirk", Rows: []Row{
		all("collects small useless keys"),
		all("hums when nervous"),
		all("names every animal they meet"),
		all("counts things under their breath"),
		all("always sits facing the door"),
		all("keeps a journal of other people's sins"),
		all("eats only one kind of food"),
		all("talks to the dead as if they are listening"),
		all("never says goodbye"),
		all("carries a lucky charm everywhere"),
		all("sketches people without asking"),
		all("cracks their knuckles before lying"),
		all("quotes a book nobody else has read"),
		all("refuses to sleep indoors"),
		all("tells the same joke wrong every time"),
		all("touches wood after every boast"),
		all("keeps their hands always busy"),
		all("laughs at the wrong moments"),
		all("is unfailingly polite to enemies"),
		all("gives everyone a nickname"),
		// Setting-bound.
		in("checks their phone every few seconds", Modern),
		in("only drinks one brand of energy drink", Modern),
		in("talks to their ship's computer like an old friend", SciFi),
		in("still keeps paper notes, distrusting the net", SciFi, Modern),
	}},
	{ID: "secret", Label: "secret", Rows: []Row{
		all("is not who they claim to be"),
		all("once killed someone and was never caught"),
		all("informs for a powerful patron"),
		all("is slowly losing their memory"),
		all("stole what everyone thinks they earned"),
		all("is in love with someone forbidden"),
		all("has a child nobody knows about"),
		in("owes their life to a monster", Fantasy),
		all("sold out a friend"),
		all("has a price on their head elsewhere"),
		all("cannot actually read"),
		all("is heir to something they want no part of"),
		in("made a bargain that is coming due", Fantasy),
		all("started the fire everyone blames on others"),
		all("knows where something valuable is hidden"),
		all("is being blackmailed"),
		all("was raised by the enemy"),
		all("is dying and tells no one"),
		all("faked their own death once"),
		all("hears a voice nobody else can"),
		// Setting-bound.
		in("is in witness protection", Modern),
		in("leaked the files that sank their old company", Modern, SciFi),
		in("keeps a second family in another city", Modern),
		in("is a clone of someone who died", SciFi),
		in("carries an illegal implant", SciFi),
		in("smuggled something alive aboard", SciFi),
	}},
	{ID: "voice", Label: "talks", Rows: []Row{
		all("in short, clipped sentences"),
		in("in flowery, old-fashioned speech", Fantasy),
		all("with endless questions"),
		all("in proverbs and sayings"),
		all("loudly, as if across a field"),
		all("softly, so people lean in"),
		all("with dry, deadpan humour"),
		all("in a rush, tripping over words"),
		all("with a thick regional accent"),
		all("formally, even with friends"),
		all("in teasing, playful jabs"),
		all("bluntly, with no tact at all"),
		all("in riddles when cornered"),
		all("slowly, weighing every word"),
		all("with constant swearing"),
		all("warmly, using pet names"),
		all("in a nervous stammer"),
		all("like a storyteller, always performing"),
		all("with sharp sarcasm"),
		all("barely at all, letting silences answer"),
		// Setting-bound.
		in("in slang and abbreviations", Modern),
		in("in technical jargon, even about feelings", SciFi, Modern),
	}},
}

// Roll rolls every table for a setting ("" for rows that fit any world), keeping the rows
// locked by table id even when they do not fit it (the user chose them). A locked index out
// of range is rolled like the rest.
func Roll(locked map[string]int, setting string, r *rand.Rand) []Trait {
	out := make([]Trait, 0, len(Tables))
	for _, tb := range Tables {
		i, ok := locked[tb.ID]
		if !ok || i < 0 || i >= len(tb.Rows) {
			var fit []int
			for j, row := range tb.Rows {
				if row.Fits(setting) {
					fit = append(fit, j)
				}
			}
			i = fit[r.IntN(len(fit))]
		}
		out = append(out, Trait{Table: tb.ID, Row: i, Text: tb.Rows[i].Text})
	}
	return out
}

// Resolve turns the screen's chosen rows back into traits, dropping unknown tables and rows:
// the prompt never reads text the screen sent.
func Resolve(rows map[string]int) []Trait {
	var out []Trait
	for _, tb := range Tables {
		if i, ok := rows[tb.ID]; ok && i >= 0 && i < len(tb.Rows) {
			out = append(out, Trait{Table: tb.ID, Row: i, Text: tb.Rows[i].Text})
		}
	}
	return out
}

// ValidSetting says s is one of Settings, or "" for none.
func ValidSetting(s string) bool { return s == "" || slices.Contains(Settings, s) }

// cues are words that give a world's setting away, in the app's two languages. Spanish words
// that are as common in any setting ("señor", "espacio", "estación", "futuro") are left out.
var cues = map[string][]string{
	Fantasy: {"kingdom", "kingdoms", "magic", "magical", "sword", "swords", "dragon", "dragons", "elf", "elves", "elven",
		"dwarf", "dwarves", "castle", "castles", "knight", "knights", "wizard", "wizards", "witch", "witches", "sorcery",
		"tavern", "realm", "realms", "orc", "orcs", "spell", "spells", "lord", "lords", "noble", "nobles", "medieval",
		"guild", "guilds", "temple", "gods", "duke", "baron", "peasants", "village",
		"reino", "reinos", "magia", "mágico", "mágica", "espada", "espadas", "dragón", "dragones", "elfo", "elfos",
		"élfico", "élfica", "enano", "enanos", "castillo", "castillos", "caballero", "caballeros", "mago", "magos",
		"bruja", "brujas", "hechicería", "taberna", "orco", "orcos", "hechizo", "hechizos", "nobleza", "medieval",
		"gremio", "gremios", "templo", "dioses", "duque", "barón", "campesinos", "aldea", "aldeas"},
	Modern: {"city", "phone", "phones", "smartphone", "car", "cars", "office", "apartment", "apartments", "police",
		"internet", "college", "university", "school", "highway", "subway", "corporation", "company", "startup",
		"modern", "contemporary", "downtown", "suburb", "suburbs", "hospital", "tokyo", "york", "london", "bar",
		"club", "nightclub", "mall", "taxi", "detective", "cop", "cops", "social", "media",
		"ciudad", "teléfono", "móvil", "móviles", "coche", "coches", "oficina", "apartamento", "policía", "universidad",
		"instituto", "autopista", "metro", "empresa", "corporación", "corporaciones", "moderno", "moderna",
		"contemporáneo", "contemporánea", "barrio", "hospital", "discoteca", "redes", "sociales"},
	SciFi: {"space", "starship", "starships", "spaceship", "planet", "planets", "galaxy", "galactic", "android",
		"androids", "cyborg", "cyborgs", "laser", "lasers", "colony", "colonies", "orbital", "station", "alien",
		"aliens", "cyberpunk", "megacorp", "megacorps", "implant", "implants", "ai", "robot", "robots", "hyperspace",
		"fleet", "sci-fi", "future", "futuristic", "mars", "asteroid", "neon",
		"espacial", "nave", "naves", "planeta", "planetas", "galaxia", "galáctico", "galáctica", "androide",
		"androides", "cíborg", "cíborgs", "láser", "colonia", "colonias", "alienígena", "alienígenas", "ciberpunk",
		"megacorporación", "implante", "implantes", "ia", "robots", "hiperespacio", "flota", "futurista", "marte",
		"asteroide", "neón"},
}

// Guess reads a setting from a world's name and description: the one whose cue words come up
// most, if any come up at least twice and clearly more than the others; "" otherwise.
func Guess(text string) string {
	count := map[string]int{}
	for _, w := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) && r != '-' }) {
		for s, ws := range cues {
			if slices.Contains(ws, w) {
				count[s]++
			}
		}
	}
	best, second := "", 0
	for _, s := range Settings {
		switch n := count[s]; {
		case best == "" || n > count[best]:
			if best != "" {
				second = max(second, count[best])
			}
			best = s
		default:
			second = max(second, n)
		}
	}
	if count[best] < 2 || count[best] <= second {
		return ""
	}
	return best
}
