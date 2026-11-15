package app

import (
	"context"
	"encoding/json"
	"strings"
	"unicode/utf8"

	"ipg/internal/slop"
	"ipg/internal/store"
)

// SlopOptions say which phrases story generations avoid: the user's list, and, with Auto, the
// phrases the latest replies keep repeating (slop.Repeats). App-wide.
type SlopOptions struct {
	On      bool     `json:"on"`
	Auto    bool     `json:"auto"`
	Phrases []string `json:"phrases"`
}

const slopOptionsKey = "slop.options"

// Limits on the user's list and on what one generation sends.
const (
	maxSlopPhrases   = 300
	maxSlopPhraseLen = 80
	// koboldBanCap stays under KoboldCpp's ban_token_max (768).
	koboldBanCap = 700
	// maxAvoidNote caps the phrases a note names where nothing can ban them.
	maxAvoidNote = 12
)

func defaultSlopOptions() SlopOptions {
	return SlopOptions{On: true, Auto: true, Phrases: append([]string{}, slop.Defaults...)}
}

func loadSlopOptions(ctx context.Context, st *store.Store) SlopOptions {
	o := defaultSlopOptions()
	if raw, err := st.Setting(ctx, slopOptionsKey, ""); err == nil && raw != "" {
		_ = json.Unmarshal([]byte(raw), &o)
	}
	return o.clamped()
}

func saveSlopOptions(ctx context.Context, st *store.Store, o SlopOptions) error {
	raw, _ := json.Marshal(o.clamped())
	return st.SetSetting(ctx, slopOptionsKey, string(raw))
}

// clamped trims the list, drops blanks and repeats (ignoring case) and caps it.
func (o SlopOptions) clamped() SlopOptions {
	seen := map[string]bool{}
	out := []string{}
	for _, p := range o.Phrases {
		p = strings.Join(strings.Fields(p), " ")
		if p == "" || utf8.RuneCountInString(p) > maxSlopPhraseLen {
			continue
		}
		k := strings.ToLower(p)
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, p)
		if len(out) == maxSlopPhrases {
			break
		}
	}
	o.Phrases = out
	return o
}

// banPlan is what one story generation avoids.
type banPlan struct {
	// auto are the repeats found in the latest replies, user the user's own list.
	auto []string
	user []string
	// tokens is the ban list sent to KoboldCpp, note the line for servers
	// that cannot ban.
	tokens []string
	note   []string
}

// all is every phrase avoided, the repeats first, for the preview.
func (b banPlan) all() []string {
	return dedupeFold(append(append([]string{}, b.auto...), b.user...))
}

// planBans decides what a story generation avoids, from the history it is built over.
func planBans(o SlopOptions, sc scene, history []store.Message, kobold bool) banPlan {
	var b banPlan
	if !o.On {
		return b
	}
	b.user = o.Phrases
	if o.Auto {
		var replies []string
		for _, m := range history {
			if m.Role == store.RoleCharacter || m.Role == store.RoleNarrator {
				replies = append(replies, m.Content)
			}
		}
		for _, r := range slop.Repeats(replies, slopKeep(sc)) {
			b.auto = append(b.auto, r.Phrase)
		}
	}
	phrases := b.all()
	if kobold {
		// KoboldCpp matches bans ignoring case (measured), so one spelling covers a phrase
		// that opens a sentence.
		if len(phrases) > koboldBanCap {
			phrases = phrases[:koboldBanCap]
		}
		b.tokens = phrases
		return b
	}
	if len(phrases) > maxAvoidNote {
		phrases = phrases[:maxAvoidNote]
	}
	b.note = phrases
	return b
}

// slopKeep lists the names a repeated phrase must not hold: the cast, the place, its parts and
// the ways on.
func slopKeep(sc scene) []string {
	var keep []string
	for _, c := range sc.cast {
		keep = append(keep, c.Name)
	}
	if sc.location != nil {
		keep = append(keep, sc.location.Name)
		keep = append(keep, sc.location.Spots...)
	}
	for _, e := range sc.exits {
		keep = append(keep, e.Name)
	}
	return keep
}

func dedupeFold(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, p := range in {
		k := strings.ToLower(p)
		if !seen[k] {
			seen[k] = true
			out = append(out, p)
		}
	}
	return out
}

// banExtra is the request field carrying KoboldCpp's ban list, or nil.
func banExtra(b banPlan) map[string]any {
	if len(b.tokens) == 0 {
		return nil
	}
	return map[string]any{"banned_tokens": b.tokens}
}

// mode says how a plan avoids its phrases, for the preview.
func (b banPlan) mode() string {
	switch {
	case len(b.tokens) > 0:
		return "ban"
	case len(b.note) > 0:
		return "note"
	}
	return ""
}

// SlopOptions returns which phrases story generations avoid.
func (s *SettingsService) SlopOptions(ctx context.Context) SlopOptions {
	return loadSlopOptions(ctx, s.st)
}

// SaveSlopOptions stores them and returns them as kept (trimmed, without repeats).
func (s *SettingsService) SaveSlopOptions(ctx context.Context, o SlopOptions) (SlopOptions, error) {
	if err := saveSlopOptions(ctx, s.st, o); err != nil {
		return SlopOptions{}, codedStorageErr(err)
	}
	return loadSlopOptions(ctx, s.st), nil
}

// SlopDefaults is the list the app starts with, for "Restore the defaults".
func (s *SettingsService) SlopDefaults() []string {
	return append([]string{}, slop.Defaults...)
}
