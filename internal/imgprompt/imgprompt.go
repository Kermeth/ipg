// Package imgprompt writes prompts for an image model (Anima's conventions first) that the
// user copies into an image tool such as InvokeAI. The app never runs an image model: these
// are assembled from app state alone, with no model call, so they can be copied while the
// story model is not loaded. Pure.
//
// The prompt holds only what the app knows: who is in the picture and how it is framed.
// Quality, safety and artist tags, style and the negative prompt are the user's, set in their
// image tool (an InvokeAI style preset wraps this prompt with them), so a change of model or
// taste never needs this app. Anima's guide is followed for the rest: the count tag first,
// lowercase tags with spaces instead of underscores. Our characters are original, so there are
// no character or series tags: their appearance carries who they are, which the guide asks for
// anyway. No weights are written, since InvokeAI and Anima's own tools spell them differently.
package imgprompt

import (
	"regexp"
	"slices"
	"strings"
)

// Kind is what a prompt is for.
type Kind string

const (
	// Portrait is head and shoulders, for the main picture.
	Portrait Kind = "portrait"
	// Sprite is the character standing on a plain ground, for the stage.
	Sprite Kind = "sprite"
	// Expressions is the sprite once per expression label, same seed, for the faces.
	Expressions Kind = "expressions"
	// Backdrop is a place with nobody in it, behind the stage.
	Backdrop Kind = "backdrop"
)

// MaxPlace is how much of a place's description a backdrop prompt carries.
const MaxPlace = 400

// Input is what a prompt is made from.
type Input struct {
	Kind Kind
	// Appearance is the character's lasting look as tags (characters.appearance).
	Appearance string
	// Outfit is what they wear now, from the tracker; may be prose.
	Outfit string
	// Expression is a label ("joy") for a portrait or a sprite; "" is none.
	Expression string
	// Labels are the expressions an Expressions prompt makes.
	Labels []string
	// Place and Description are a backdrop's location.
	Place       string
	Description string
	Indoors     bool
	// Minute is the minute of the day (0..1439) the backdrop is lit for, or -1 for none.
	Minute int
}

// Prompt is a prompt to copy. For Expressions, Positive is one InvokeAI dynamic prompt
// ("{smile|frown}") making the whole set, and Lines holds the same set as one full prompt per
// label, in the order of Labels.
type Prompt struct {
	Positive string   `json:"positive"`
	Labels   []string `json:"labels"`
	Lines    []string `json:"lines"`
}

// Framing for each kind of picture.
const (
	portraitFrame = "portrait, upper body, looking at viewer, simple background"
	spriteFrame   = "full body, standing, looking at viewer, simple background, white background"
	backdropFrame = "scenery, no humans"
)

// Build writes the prompt for an input.
func Build(in Input) Prompt {
	out := Prompt{Labels: []string{}, Lines: []string{}}
	switch in.Kind {
	case Backdrop:
		out.Positive = join(Split(backdropFrame), lighting(in.Indoors, in.Minute), placeText(in.Place, in.Description))
	case Expressions:
		labels := cleanLabels(in.Labels)
		alts := make([]string, 0, len(labels))
		for _, l := range labels {
			tags := ExpressionTags(l)
			out.Labels = append(out.Labels, l)
			out.Lines = append(out.Lines, character(in, tags, spriteFrame))
			alts = append(alts, strings.Join(tags, ", "))
		}
		if len(alts) > 0 {
			// Dynamic prompts read "|" and braces; the expression tables never hold either.
			out.Positive = character(in, []string{"{" + strings.Join(alts, "|") + "}"}, spriteFrame)
		}
	case Sprite:
		out.Positive = character(in, ExpressionTags(in.Expression), spriteFrame)
	default:
		out.Positive = character(in, ExpressionTags(in.Expression), portraitFrame)
	}
	return out
}

// character writes a prompt of one character: their count tag, the rest of their appearance,
// their outfit, the expression, the framing.
func character(in Input, expression []string, frame string) string {
	look := Split(in.Appearance)
	for i, t := range look {
		if countTag.MatchString(t) {
			look = append([]string{t}, slices.Delete(look, i, i+1)...)
			break
		}
	}
	return join(look, outfit(in.Outfit), expression, Split(frame))
}

var countTag = regexp.MustCompile(`^(\d\+?|multiple|no) ?(girl|boy|other)s?$`)

// outfit turns the tracker's outfit (prose, maybe with ";" or " and ") into phrases.
func outfit(s string) []string {
	s = strings.ReplaceAll(s, ";", ",")
	var out []string
	for _, p := range Split(s) {
		p = strings.TrimSuffix(p, ".")
		for _, a := range []string{"a ", "an ", "the "} {
			p = strings.TrimPrefix(p, a)
		}
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

// lighting is the light a place has at a minute of the day.
func lighting(indoors bool, minute int) []string {
	out := []string{"outdoors"}
	if indoors {
		out[0] = "indoors"
	}
	if minute < 0 {
		return out
	}
	h := (minute / 60) % 24
	switch {
	case h >= 5 && h < 7:
		out = append(out, "dawn")
	case h >= 7 && h < 17:
		out = append(out, "day")
	case h >= 17 && h < 19:
		out = append(out, "sunset")
	case h >= 19 && h < 21:
		out = append(out, "evening")
	default:
		out = append(out, "night")
	}
	if !indoors && (h >= 21 || h < 5) {
		out = append(out, "night sky")
	}
	if indoors && (h >= 19 || h < 6) {
		out = append(out, "dim lighting")
	}
	return out
}

// placeText describes a place in a sentence, which Anima reads alongside the tags.
func placeText(name, desc string) []string {
	name = strings.Join(strings.Fields(name), " ")
	desc = strings.Join(strings.Fields(desc), " ")
	if r := []rune(desc); len(r) > MaxPlace {
		desc = string(r[:MaxPlace])
		if i := strings.LastIndexAny(desc, ".!?"); i > MaxPlace/2 {
			desc = desc[:i+1]
		}
	}
	switch {
	case name == "" && desc == "":
		return nil
	case desc == "":
		return []string{name}
	case name == "":
		return []string{desc}
	}
	// Kept whole: commas inside the description are not tag separators.
	return []string{name + ". " + desc}
}

// Clip collapses whitespace and cuts text to at most n runes.
func Clip(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		s = string(r[:n])
	}
	return s
}

// Split reads a comma-separated list of tags, normalised: lowercase, spaces instead of
// underscores, single spaces, blanks dropped.
func Split(s string) []string {
	var out []string
	for t := range strings.SplitSeq(s, ",") {
		if t = Tag(t); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// Tag normalises one tag the way Anima was trained: lowercase, spaces for underscores.
func Tag(t string) string {
	t = strings.ToLower(strings.ReplaceAll(t, "_", " "))
	return strings.Join(strings.Fields(t), " ")
}

// join writes groups of tags as one prompt, dropping a tag already written.
func join(groups ...[]string) string {
	seen := map[string]bool{}
	var out []string
	for _, g := range groups {
		for _, t := range g {
			if t == "" || seen[t] {
				continue
			}
			seen[t] = true
			out = append(out, t)
		}
	}
	return strings.Join(out, ", ")
}

// cleanLabels drops blank and repeated labels.
func cleanLabels(in []string) []string {
	var out []string
	for _, l := range in {
		if l = Tag(l); l != "" && !slices.Contains(out, l) && !strings.ContainsAny(l, "{}|") {
			out = append(out, l)
		}
	}
	return out
}
