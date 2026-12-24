package prompt

import "strings"

// BlockWorldRules names the world rules' share of a prompt, for the preview and the trace.
const BlockWorldRules = "worldRules"

// RuleLines splits a world's rules, one a line, dropping blank lines and typed bullets.
func RuleLines(rules string) []string {
	var out []string
	for _, l := range strings.Split(rules, "\n") {
		l = strings.TrimSpace(l)
		for _, b := range []string{"- ", "* ", "• "} {
			l = strings.TrimSpace(strings.TrimPrefix(l, b))
		}
		if l != "" && l != "-" && l != "*" && l != "•" {
			out = append(out, l)
		}
	}
	return out
}

// worldRulesBlock is what a story prompt says of the world's rules. It goes after the history,
// where models follow it best, and whatever the preset switches off.
func (in Input) worldRulesBlock(ex func(string) string) string {
	rules := RuleLines(ex(in.WorldRules))
	if len(rules) == 0 {
		return ""
	}
	return "[Rules of this world. They hold whatever anyone attempts, believes, claims or rolls:\n- " +
		strings.Join(rules, "\n- ") + "\n" +
		"First see whether what was just attempted breaks a rule. If it does, it cannot do what the rule forbids, " +
		"even on a full success: the success earns something short of it. If it keeps to the rules, or does exactly " +
		"what a rule asks for, the rules take nothing away: a full success does all that was attempted, now. " +
		"Show it through what happens. Never quote the rules, bring them up only when they matter, and let a " +
		"character know one only if they would have learned it.]"
}

// rulesFacts gives the world's rules to a structured call, as facts beside the world's name.
func rulesFacts(rules string) string {
	lines := RuleLines(rules)
	if len(lines) == 0 {
		return ""
	}
	return "Rules of this world, always true; nothing you write may break them:\n- " + strings.Join(lines, "\n- ") + "\n"
}
