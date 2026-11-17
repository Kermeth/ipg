package prompt

import (
	"slices"
	"strings"
	"unicode"
)

// Roles: somebody the story knows only by what they do ("the innkeeper", "a gate guard").
// Extraction marks each new person with a kind, so a role, a band of people and a kind of
// creature are never suggested as if they were somebody with a name; a role at a place can
// become a named character, whose card keeps the role so "the innkeeper" is still them.

// The kinds of a new person mention.
const (
	MentionPerson   = "person"   // somebody with a name
	MentionRole     = "role"     // one person known only by what they do
	MentionGroup    = "group"    // a band, a crowd, a faction
	MentionCreature = "creature" // a kind of beast or monster
)

// MentionKinds are the kinds extraction may give a new person, in the grammar's order.
var MentionKinds = []string{MentionPerson, MentionRole, MentionGroup, MentionCreature}

// MaxRole caps a role's length.
const MaxRole = 60

// articles are dropped from the front of a role or a name used as one.
var articles = []string{"the ", "a ", "an ", "el ", "la ", "los ", "las ", "un ", "una "}

// stripArticle drops one leading article, ignoring case.
func stripArticle(s string) string {
	l := strings.ToLower(s)
	for _, a := range articles {
		if strings.HasPrefix(l, a) {
			return strings.TrimSpace(s[len(a):])
		}
	}
	return s
}

// CleanRole is a role as stored: one line, lowercase, no leading article, capped.
func CleanRole(s string) string {
	s = strings.ToLower(strings.Join(strings.Fields(s), " "))
	s = strings.Trim(stripArticle(s), `"*.,;:`)
	if r := []rune(s); len(r) > MaxRole {
		s = strings.TrimSpace(string(r[:MaxRole]))
	}
	return s
}

// RoleHead is the word a role is matched by: "innkeeper of the Rusty Anchor" and "the
// Anchor's innkeeper" are "innkeeper", "gate guard" is "guard". Empty for an empty role.
func RoleHead(role string) string {
	s := CleanRole(role)
	if i := strings.LastIndex(s, "'s "); i >= 0 {
		s = s[i+3:]
	}
	for _, sep := range []string{" · ", " of ", " at ", " from ", " in ", " de ", " del ", " en "} {
		if i := strings.Index(s, sep); i >= 0 {
			s = s[:i]
		}
	}
	f := strings.Fields(s)
	if len(f) == 0 {
		return ""
	}
	return strings.TrimFunc(f[len(f)-1], func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

// SameRole says two roles are the same job: their head words match.
func SameRole(a, b string) bool {
	ha, hb := RoleHead(a), RoleHead(b)
	return ha != "" && ha == hb
}

// RoleLabel is how a role reads in a prompt: as written, with no article, since the story
// may not be in English ("innkeeper", "posadero").
func RoleLabel(role string) string {
	return CleanRole(role)
}

// RoleAt is a role with its place, in no language: "posadero · El Ancla Oxidada". A role that
// already names the place stays as it is.
func RoleAt(role, place string) string {
	role = strings.Join(strings.Fields(role), " ")
	if place == "" || strings.Contains(strings.ToLower(role), strings.ToLower(place)) {
		return role
	}
	return role + " · " + place
}

// hasUpper says a string holds an uppercase letter.
func hasUpper(s string) bool {
	return strings.IndexFunc(s, unicode.IsUpper) >= 0
}

// looksNamed says a mention's name reads as somebody's name: it holds a capital letter that
// is not only an article's ("the innkeeper" and "innkeeper" are not; "the Grey Widow" is).
func looksNamed(name string) bool {
	return hasUpper(stripArticle(name))
}

// plural guesses a common noun phrase is plural ("bandits", "the guards"), from its last word.
func plural(s string) bool {
	f := strings.Fields(strings.ToLower(s))
	if len(f) == 0 {
		return false
	}
	w := f[len(f)-1]
	return len([]rune(w)) > 3 && strings.HasSuffix(w, "s") && !strings.HasSuffix(w, "ss") && !strings.HasSuffix(w, "us") &&
		!strings.HasSuffix(w, "és")
}

// classifyMention settles a new person mention's kind, name and role from what the model
// wrote, which is untrusted: a missing kind is a person; a "person" whose name is no name
// ("innkeeper", "the guards") becomes a role or a group; a role whose name is a real name
// distinct from the role is a person with that role; a role-only mention's name is cleared.
func classifyMention(m Mention) Mention {
	m.Kind = strings.ToLower(strings.TrimSpace(m.Kind))
	m.Role = CleanRole(m.Role)
	switch m.Kind {
	case MentionPerson, MentionRole, MentionGroup, MentionCreature:
	default:
		m.Kind = MentionPerson
	}
	if m.Kind == MentionGroup || m.Kind == MentionCreature {
		if m.Name == "" {
			m.Name = m.Role
		}
		return m
	}
	named := m.Name != "" && looksNamed(m.Name) && !strings.EqualFold(stripArticle(m.Name), m.Role) &&
		!(m.Role == "" && m.Kind == MentionRole)
	if named {
		m.Kind = MentionPerson
		return m
	}
	// No name: what is written is what they are.
	if m.Role == "" {
		m.Role = CleanRole(m.Name)
	}
	if plural(RoleHead(m.Role)) && !looksNamed(m.Name) {
		m.Kind = MentionGroup
		m.Name = m.Role
		return m
	}
	m.Kind, m.Name = MentionRole, ""
	return m
}

// knownPeople is the known list as the prompt shows it: a carded role at this place reads
// "Bram (the innkeeper)", so the model names Bram rather than the innkeeper.
func (in ExtractInput) knownPeople() []string {
	out := make([]string, 0, len(in.KnownPeople)+len(in.Unnamed))
	defer func() {
		for _, u := range in.Unnamed {
			if l := RoleLabel(u); l != "" {
				out = append(out, l+" (no name yet)")
			}
		}
	}()
	for _, n := range in.KnownPeople {
		for _, r := range in.KnownRoles {
			if SameName(r.Name, n) && RoleLabel(r.Role) != "" {
				n += " (" + RoleLabel(r.Role) + ")"
				break
			}
		}
		out = append(out, n)
	}
	return out
}

// newPeople keeps the new person mentions worth anything: each classified (classifyMention),
// named ones as newMentions keeps them, role-only ones once per role and never a role the
// cast holds here (KnownRoles), groups and creatures once per name. At most
// MaxMentionsPerWin.
func newPeople(in []Mention, known []string, roles []KnownRole, text string) []Mention {
	var named, rest []Mention
	for _, m := range in {
		m.Name = strings.Trim(strings.Join(strings.Fields(m.Name), " "), `"*.`)
		// "Innkeeper" as a name, where the story only ever writes "the innkeeper", is no name.
		if (m.Kind == "" || strings.EqualFold(m.Kind, MentionPerson)) && commonNoun(m.Name, text) {
			m.Name = strings.ToLower(m.Name)
			m.Kind = ""
		}
		// Somebody known, however written ("the torvin"), is never new: checked before the
		// lowercase name could pass for a role.
		if m.Name != "" && slices.ContainsFunc(known, func(k string) bool { return strings.EqualFold(stripArticle(m.Name), stripArticle(k)) }) {
			continue
		}
		m = classifyMention(m)
		if m.Kind == MentionPerson {
			named = append(named, m)
		} else {
			rest = append(rest, m)
		}
	}
	out := newMentions(named, known)
	for _, m := range rest {
		if len(out) == MaxMentionsPerWin {
			break
		}
		dup := false
		for _, o := range out {
			if o.Kind != m.Kind {
				continue
			}
			if (m.Kind == MentionRole && SameRole(o.Role, m.Role)) ||
				(m.Kind != MentionRole && strings.EqualFold(stripArticle(o.Name), stripArticle(m.Name))) {
				dup = true
			}
		}
		if m.Kind == MentionRole {
			if m.Role == "" || verbPhrase(m.Role) {
				continue
			}
			for _, r := range roles {
				dup = dup || SameRole(r.Role, m.Role)
			}
		}
		if dup || (m.Kind != MentionRole && m.Name == "") {
			continue
		}
		m.Note = strings.Join(strings.Fields(m.Note), " ")
		if r := []rune(m.Note); len(r) > 200 {
			m.Note = string(r[:200])
		}
		out = append(out, m)
	}
	return out
}

// commonNoun says the story text writes a name only as a common noun: it occurs in lowercase
// ("the innkeeper", "bandits on the road") and never capitalised inside a sentence. A name
// the text never shows, or only at the start of a sentence, is not judged.
func commonNoun(name, text string) bool {
	name = stripArticle(name)
	if name == "" || !hasUpper(name) || text == "" {
		return false
	}
	lower, proper := false, false
	ln, lt := strings.ToLower(name), strings.ToLower(text)
	for i := 0; ; {
		j := strings.Index(lt[i:], ln)
		if j < 0 {
			break
		}
		at := i + j
		end := at + len(ln)
		i = end
		if !wordEdge(text, at-1) || !wordEdge(text, end) {
			continue
		}
		got := text[at:end]
		if !hasUpper(got) {
			lower = true
			continue
		}
		if !sentenceStart(text, at) && !afterArticle(text, at) {
			proper = true
		}
	}
	return lower && !proper
}

// wordEdge says the byte at i is outside the text or not part of a word.
func wordEdge(s string, i int) bool {
	if i < 0 || i >= len(s) {
		return true
	}
	r := rune(s[i])
	return r < 0x80 && !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '\''
}

// sentenceStart says the text at i opens a sentence, a line or a quote.
func sentenceStart(s string, i int) bool {
	for i--; i >= 0; i-- {
		switch c := s[i]; {
		case c == ' ' || c == '\t' || c == '"' || c == '*' || c == '(' || c == '\'':
			continue
		case c == '.' || c == '!' || c == '?' || c == '\n' || c == ':':
			return true
		default:
			if c >= 0x80 {
				continue // the bytes of a typographic quote or dash
			}
			return false
		}
	}
	return true
}

// afterArticle says the word at i follows an article ("The Innkeeper" in a title).
func afterArticle(s string, i int) bool {
	before := strings.ToLower(strings.TrimRight(s[:i], " "))
	for _, a := range articles {
		a = strings.TrimSpace(a)
		if strings.HasSuffix(before, a) && wordEdge(before, len(before)-len(a)-1) {
			return true
		}
	}
	return false
}

// alignRoles gives a role-only new person the word the events call them by. Asked for a role,
// a model may describe the job ("dueño de el ancla oxidada", "runs the inn") while every
// event says "el posadero": when a role matches no event's characters and the events name
// exactly one other person by a role nobody accounts for, that is the one.
func alignRoles(people []Mention, events []ExtractedEvent, known []KnownRole) []Mention {
	var said []string
	for _, e := range events {
		for _, n := range e.Characters {
			m := ClassifyName(n)
			if m.Kind != MentionRole || m.Role == "" || slices.ContainsFunc(said, func(r string) bool { return SameRole(r, m.Role) }) {
				continue
			}
			if slices.ContainsFunc(known, func(k KnownRole) bool { return SameRole(k.Role, m.Role) }) {
				continue
			}
			said = append(said, m.Role)
		}
	}
	free := slices.DeleteFunc(slices.Clone(said), func(r string) bool {
		return slices.ContainsFunc(people, func(p Mention) bool { return p.Kind == MentionRole && SameRole(p.Role, r) })
	})
	var odd []int
	for i, p := range people {
		if p.Kind == MentionRole && !slices.ContainsFunc(said, func(r string) bool { return SameRole(r, p.Role) }) {
			odd = append(odd, i)
		}
	}
	if len(odd) == 1 && len(free) == 1 {
		people[odd[0]].Role = free[0]
	}
	return people
}

// LoreKey is how a band or a kind of creature is matched: lowercase, no article, and a
// final -s dropped from the last word, so "the Bandits", "bandit" and "bandidos"/"bandido"
// are one.
func LoreKey(name string) string {
	s := strings.ToLower(stripArticle(strings.Join(strings.Fields(name), " ")))
	if f := strings.Fields(s); len(f) > 0 {
		w := f[len(f)-1]
		if len([]rune(w)) > 3 && strings.HasSuffix(w, "s") && !strings.HasSuffix(w, "ss") {
			f[len(f)-1] = strings.TrimSuffix(w, "s")
		}
		s = strings.Join(f, " ")
	}
	return s
}

// LoreKeys are the keys a lore entry for a band or a creature activates on: the name as the
// story writes it, without its article, and its singular or plural.
func LoreKeys(name string) []string {
	base := strings.ToLower(stripArticle(strings.Join(strings.Fields(name), " ")))
	if base == "" {
		return nil
	}
	out := []string{base}
	if k := LoreKey(base); k != base {
		out = append(out, k)
	} else if !strings.Contains(base, " ") {
		out = append(out, base+"s")
	}
	return out
}

// TextMentions says a sentence speaks of a band or a creature by name, in either number.
func TextMentions(text, name string) bool {
	key := LoreKey(name)
	if key == "" {
		return false
	}
	low := " " + strings.Join(strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '\''
	}), " ") + " "
	if strings.Contains(key, " ") {
		return strings.Contains(low, " "+key+" ") || strings.Contains(low, " "+key+"s ")
	}
	for _, w := range strings.Fields(low) {
		if LoreKey(w) == key {
			return true
		}
	}
	return false
}

// verbPhrase says a role is a clause the model wrote instead of a job ("runs the rusty
// anchor", "works at the docks"): a first word ending in -s followed by an article or a
// preposition.
func verbPhrase(role string) bool {
	f := strings.Fields(strings.ToLower(role))
	if len(f) < 2 || !strings.HasSuffix(f[0], "s") || strings.HasSuffix(f[0], "ss") {
		return false
	}
	switch f[1] {
	case "the", "a", "an", "at", "in", "on", "for", "with", "from", "to", "el", "la", "en":
		return true
	}
	return false
}

// TextNamesRole says a sentence speaks of somebody by the role: "The innkeeper poured",
// "Aria paid the innkeeper", "el posadero". The head word must follow an article or a
// possessive, so "innkeepers" or "an innkeeper's guild" in passing are not enough.
func TextNamesRole(text, role string) bool {
	head := RoleHead(role)
	if head == "" {
		return false
	}
	words := strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '\''
	})
	for i, w := range words {
		if w != head || i == 0 {
			continue
		}
		switch p := words[i-1]; {
		case p == "the" || p == "this" || p == "that" || p == "his" || p == "her" || p == "their" ||
			p == "el" || p == "la" || p == "al" || p == "del" || p == "su" || p == "este" || p == "esta" || p == "ese" || p == "esa":
			return true
		case strings.HasSuffix(p, "'s"):
			return true
		}
	}
	return false
}

// ClassifyMention settles a person mention's kind, name and role (see classifyMention).
func ClassifyMention(m Mention) Mention {
	m.Name = strings.Trim(strings.Join(strings.Fields(m.Name), " "), "\"*.")
	return classifyMention(m)
}

// ClassifyName reads how the story named somebody, with no other word on them: a name is a
// person, "the innkeeper" a role, "the guards" a group.
func ClassifyName(name string) Mention {
	return classifyMention(Mention{Name: strings.Trim(strings.Join(strings.Fields(name), " "), "\"*.")})
}
