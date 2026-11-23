package prompt

import (
	"regexp"
	"strings"
)

// Rolls are the model's call (the Dice block teaches the marker), and a small model often
// decides an attempt itself instead: told "I try to read her notes without her noticing", it
// wrote that she noticed. So when the player's own line reads as an attempt, the reply gets a
// short reminder last in the prompt (AttemptRule). Go only spots the wording; the model still
// judges whether the outcome is uncertain, and its difficulty and tags.

// attemptCues are the words a line attempting something uncertain is written with, in English
// and Spanish: trying, stealth, deceit, force, daring moves. A cue only adds the reminder,
// which still lets the model decide a routine action, so a loose match costs little.
var attemptCues = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:` + strings.Join([]string{
	// trying
	`try(?:ing)? to`, `tries to`, `tried to`, `attempt(?:s|ed|ing)? to`, `(?:I|we) attempt`, `attempting`, `do my best to`, `manage to`,
	`intent[oaé]r?`, `intentando`, `trat[oaé] de`, `tratando de`, `procur[oaé]r?`, `me arriesgo`,
	// stealth
	`without (?:him|her|them|anyone|anybody|being) (?:notic|see|hear|spot)\p{L}*`, `unnoticed`, `unseen`,
	`sneak\p{L}*`, `sin que`, `sin ser (?:vist|oíd|descubiert)\p{L}*`, `a escondidas`, `sigilosamente`,
	`con sigilo`, `me escabullo`, `escabull\p{L}*`, `de reojo`, `a hurtadillas`,
	// deceit and persuasion
	`lie to`, `(?:I|we) lie(?:,| about| that| through)`, `bluff\p{L}*`, `persuade\p{L}*`, `convince\p{L}*`, `pickpocket\p{L}*`, `steal\p{L}*`,
	`swipe (?:his|her|their|the)`, `miento`, `mentir\p{L}*`, `engañ\p{L}*`, `convenc\p{L}*`,
	`persuad\p{L}*`, `rob[oaá]r?`, `hurt[oaá]r?`, `farol\p{L}*`,
	// force and daring
	`force (?:the|it|open)`, `pick the lock`, `break (?:down|free|open|through)`, `dodge\p{L}*`,
	`leap\p{L}*`, `climb\p{L}*`, `wrestle\p{L}*`, `forz[oaá]r?`, `esquiv\p{L}*`, `trep[oaá]r?`,
	`salt[oaá]r? (?:sobre|hacia|por|al|a la)`, `me lanzo`, `forceje\p{L}*`, `desarm\p{L}*`,
}, "|") + `)(?:[^\p{L}]|$)`)

// Attempts reports whether the player's line, outside what they say aloud, reads as an attempt
// at something whose outcome may be uncertain. Speech is left out: "Try to keep up," she says
// attempts nothing.
func Attempts(line string) bool {
	return attemptCues.MatchString(narrationOf(line))
}

// narrationOf is a line without its quoted or dash-led speech.
func narrationOf(text string) string {
	var b strings.Builder
	for _, it := range lexProse([]rune(text)) {
		if it.kind != runSpeech {
			b.WriteString(it.text)
			b.WriteByte(' ')
		}
	}
	return b.String()
}

// AttemptRule is the reminder for a reply to a line that attempts something, naming who
// attempts it as the roll marker should. It repeats the Dice block's marker, since a rule read
// last is the one a small model follows.
func AttemptRule(player string) string {
	return "[" + player + "'s last line attempts something. If its outcome is genuinely uncertain and it " +
		"matters, do not decide it: write up to the moment it hangs in the balance, then ask for a roll on " +
		"its own line and stop: [[roll: " + player + " | what they attempt | easy, normal or hard | " +
		"strengths or weaknesses that apply]]. If it is routine, just continue.]"
}
