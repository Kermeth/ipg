package prompt

import "strings"

// Bond is a relationship from before the story: With is a name or "{{user}}".
type Bond struct {
	With string
	Bond string
}

// BondIsPlayer says a bond's With means the player.
func BondIsPlayer(with string) bool {
	w := strings.ToLower(strings.TrimSpace(with))
	return w == "{{user}}" || w == "user" || w == "you"
}

// SameName says two names mean one person: equal, or one is the other's first name
// ("Alise" and "Alise Vane"), ignoring case.
func SameName(a, b string) bool {
	a, b = strings.TrimSpace(a), strings.TrimSpace(b)
	if a == "" || b == "" {
		return false
	}
	if strings.EqualFold(a, b) {
		return true
	}
	fa, fb := strings.Fields(a), strings.Fields(b)
	return (len(fa) == 1 && strings.EqualFold(fa[0], fb[0])) || (len(fb) == 1 && strings.EqualFold(fb[0], fa[0]))
}

// bondName is who a bond points at, as the prompt names them.
func (in Input) bondName(b Bond) string {
	if BondIsPlayer(b.With) {
		return in.Player.Name
	}
	return b.With
}

// bondTarget is the person a bond points at among the player and the present cast, or "".
func (in Input) bondTarget(owner Character, b Bond) string {
	if BondIsPlayer(b.With) || (in.Player.Name != "" && SameName(b.With, in.Player.Name)) {
		if owner.ID != "" && owner.ID == in.Player.ID {
			return ""
		}
		return in.Player.Name
	}
	for _, c := range in.Present {
		if c.ID != owner.ID && SameName(b.With, c.Name) {
			return c.Name
		}
	}
	return ""
}

// bondLines is every bond of the speaker, present or not: who they are to others.
func (in Input) bondLines(c Character, ex func(string) string) string {
	var lines []string
	for _, b := range c.Bonds {
		name := in.bondName(b)
		if name == "" || (c.ID != "" && c.ID == in.Player.ID && SameName(name, in.Player.Name)) {
			continue
		}
		lines = append(lines, "- "+name+": "+ex(b.Bond))
	}
	if len(lines) == 0 {
		return ""
	}
	return "Who they are to others, from before the story:\n" + strings.Join(lines, "\n")
}

// bondsHere is a present person's bonds with the others here, for the cast list.
func (in Input) bondsHere(c Character) string {
	ex := in.exFor(c)
	var parts []string
	for _, b := range c.Bonds {
		if name := in.bondTarget(c, b); name != "" {
			parts = append(parts, "to "+name+": "+ex(b.Bond))
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return "(" + strings.Join(parts, "; ") + ")"
}
