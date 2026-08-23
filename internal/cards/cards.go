// Package cards reads a SillyTavern character card into this app's fixed shape.
//
// It is the only place in the project that parses a file somebody else wrote, and it is
// treated accordingly: every length is bounded before anything is allocated, and several
// fields of the format are dropped on purpose rather than mapped.
//
// The dropped ones are the point. An imported card is untrusted third-party text on its way
// into a system prompt, and `system_prompt` and `post_history_instructions` are fields whose
// literal purpose is to override the instructions this app gives its own agents. They are not
// mapped anywhere and never will be. `character_book` is the tempting one — it is a lorebook,
// and this app has canon — but canon is authored by the player, not imported from a stranger,
// and a lorebook that silently joined it would be indistinguishable from something they wrote.
// `tags` is gallery metadata ("female", "fantasy"), not character traits, and mapping it would
// bypass the propose-then-accept review that exists so nothing reaches a sheet unread.
//
// Pure: bytes in, a card out. No I/O, no clock.
package cards

import (
	"bytes"
	"compress/zlib"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"unicode"
)

// ErrNotACard means the bytes are neither a card nor a PNG carrying one.
var ErrNotACard = errors.New("not a character card")

// Limits. A card is a file downloaded from a stranger, so every one of these is checked
// before the allocation it guards, not after.
const (
	// MaxInput bounds the whole file. Generous for a card with a portrait in it.
	MaxInput = 8 << 20
	// maxChunk bounds one PNG chunk's declared length. A four-byte length field can claim
	// 4 GiB, and a truncated file will.
	maxChunk = 8 << 20
	// maxChunks bounds how far into a file we look for the text. A card's metadata is near
	// the front; anything scanning past this is not a card, it is a denial of service.
	maxChunks = 512
	// maxJSON bounds the decoded metadata, including anything a zlib stream expands to.
	maxJSON = 4 << 20
)

// Card is the eight authored fields, in this app's shape rather than SillyTavern's.
type Card struct {
	Appearance    string
	Manner        string
	Background    string
	Beliefs       string
	Fears         string
	Relationships string
	Secrets       string
	Speech        string
}

// Imported is one card, ready to be reviewed and saved.
type Imported struct {
	Name    string
	Persona string
	Card    Card
	// Notes is the card's own prose, assembled and labelled, for the composer to file.
	//
	// SillyTavern has three descriptive fields and this app has eight, so a direct mapping
	// leaves five of them empty and puts a wall of text in Background. The same text as notes
	// gives the composer something to sort, which is the one job it has. It is the SOURCE, not
	// a ninth field: nothing reads it during play.
	Notes string
	// Image is the PNG the card travelled in, for the portrait. Nil for a bare .json.
	Image []byte
}

// Parse reads a SillyTavern card from a .json file or from a PNG carrying one.
func Parse(data []byte) (Imported, error) {
	if len(data) == 0 {
		return Imported{}, ErrNotACard
	}
	if len(data) > MaxInput {
		return Imported{}, fmt.Errorf("%w: %d bytes is over the %d limit", ErrNotACard, len(data), MaxInput)
	}

	if bytes.HasPrefix(data, []byte(pngSignature)) {
		meta, err := pngMetadata(data)
		if err != nil {
			return Imported{}, err
		}
		card, err := fromJSON(meta)
		if err != nil {
			return Imported{}, err
		}
		card.Image = data
		return card, nil
	}
	return fromJSON(data)
}

const pngSignature = "\x89PNG\r\n\x1a\n"

// pngMetadata walks the chunk stream by hand and returns the decoded card JSON.
//
// By hand rather than by decoding the image: the metadata is what is wanted, and decoding a
// hostile PNG to reach a text chunk would expand it to pixels first.
func pngMetadata(data []byte) ([]byte, error) {
	rest := data[len(pngSignature):]

	// Two keywords, in preference order. ccv3 is the newer spec and, when both are present,
	// the more complete of the two.
	var found = map[string][]byte{}

	for chunks := 0; chunks < maxChunks && len(rest) >= 8; chunks++ {
		length := binary.BigEndian.Uint32(rest[:4])
		if length > maxChunk {
			return nil, fmt.Errorf("%w: chunk declares %d bytes", ErrNotACard, length)
		}
		kind := string(rest[4:8])
		// 8 header bytes + payload + 4 CRC. Checked against what is actually left, so a
		// truncated file stops here rather than slicing past the end.
		if uint64(len(rest)) < 8+uint64(length)+4 {
			break
		}
		payload := rest[8 : 8+length]
		rest = rest[8+length+4:]

		switch kind {
		case "tEXt", "iTXt", "zTXt":
			keyword, text, err := textChunk(kind, payload)
			if err != nil {
				continue // an unreadable text chunk is not a reason to reject the file
			}
			if keyword == "ccv3" || keyword == "chara" {
				if _, seen := found[keyword]; !seen {
					found[keyword] = text
				}
			}
		case "IEND":
			rest = nil
		}
		if rest == nil {
			break
		}
	}

	for _, keyword := range []string{"ccv3", "chara"} {
		if raw, ok := found[keyword]; ok {
			decoded, err := decodeBase64(raw)
			if err != nil {
				return nil, err
			}
			return decoded, nil
		}
	}
	return nil, fmt.Errorf("%w: the image carries no character data", ErrNotACard)
}

// textChunk splits one PNG text chunk into its keyword and its text.
func textChunk(kind string, payload []byte) (string, []byte, error) {
	sep := bytes.IndexByte(payload, 0)
	if sep < 0 {
		return "", nil, ErrNotACard
	}
	keyword := string(payload[:sep])
	body := payload[sep+1:]

	switch kind {
	case "tEXt":
		return keyword, body, nil

	case "zTXt":
		// One compression-method byte, then a zlib stream.
		if len(body) < 1 {
			return "", nil, ErrNotACard
		}
		text, err := inflate(body[1:])
		return keyword, text, err

	case "iTXt":
		// compressionFlag, compressionMethod, languageTag\0, translatedKeyword\0, text
		if len(body) < 2 {
			return "", nil, ErrNotACard
		}
		compressed := body[0] == 1
		body = body[2:]
		for i := 0; i < 2; i++ {
			at := bytes.IndexByte(body, 0)
			if at < 0 {
				return "", nil, ErrNotACard
			}
			body = body[at+1:]
		}
		if !compressed {
			return keyword, body, nil
		}
		text, err := inflate(body)
		return keyword, text, err
	}
	return "", nil, ErrNotACard
}

// inflate decompresses under a hard ceiling, because a few kilobytes of zlib expands to as
// much as the writer wants it to.
func inflate(data []byte) ([]byte, error) {
	r, err := zlib.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, ErrNotACard
	}
	defer r.Close()
	out, err := io.ReadAll(io.LimitReader(r, maxJSON+1))
	if err != nil {
		return nil, ErrNotACard
	}
	if len(out) > maxJSON {
		return nil, fmt.Errorf("%w: metadata expands past %d bytes", ErrNotACard, maxJSON)
	}
	return out, nil
}

func decodeBase64(raw []byte) ([]byte, error) {
	text := strings.TrimSpace(string(raw))
	if len(text) > maxJSON {
		return nil, fmt.Errorf("%w: metadata is %d bytes", ErrNotACard, len(text))
	}
	// Padding is inconsistent in the wild, so try strict then raw.
	if out, err := base64.StdEncoding.DecodeString(text); err == nil {
		return out, nil
	}
	out, err := base64.RawStdEncoding.DecodeString(text)
	if err != nil {
		return nil, fmt.Errorf("%w: metadata is not base64", ErrNotACard)
	}
	return out, nil
}

// spec covers V1, V2 and V3 in one shape.
//
// Only the fields that are mapped appear here. Everything else in the format — system_prompt,
// post_history_instructions, character_book, extensions, creator_notes, tags, scenario,
// first_mes — is absent by design, and a field nobody decodes is a field nobody can be
// surprised by. See the package comment.
type spec struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Personality string `json:"personality"`
	MesExample  string `json:"mes_example"`
	FirstMes    string `json:"first_mes"`
}

// fromJSON maps a card of any version.
//
// V2 and V3 wrap the character in "data"; V1 is flat. Detected by shape rather than by the
// declared spec version, since the version string is frequently wrong and the shape is not.
func fromJSON(data []byte) (Imported, error) {
	if len(data) > maxJSON {
		return Imported{}, fmt.Errorf("%w: %d bytes of metadata", ErrNotACard, len(data))
	}
	var envelope struct {
		Data json.RawMessage `json:"data"`
	}
	body := data
	if err := json.Unmarshal(data, &envelope); err == nil && len(envelope.Data) > 0 {
		var probe map[string]json.RawMessage
		if json.Unmarshal(envelope.Data, &probe) == nil {
			body = envelope.Data
		}
	}

	var raw spec
	if err := json.Unmarshal(body, &raw); err != nil {
		return Imported{}, fmt.Errorf("%w: %v", ErrNotACard, err)
	}
	name := clean(raw.Name, raw.Name)
	if name == "" {
		return Imported{}, fmt.Errorf("%w: no name", ErrNotACard)
	}

	description := clean(raw.Description, name)
	// A blank Persona makes an imported character look broken in the cast list and in every
	// prompt, so the opening sentence of the description stands in for one until the author
	// writes better.
	persona := firstSentence(description)

	speech := clean(raw.MesExample, name)
	if strings.TrimSpace(speech) == "" {
		speech = clean(raw.FirstMes, name)
	}

	manner := clean(raw.Personality, name)

	return Imported{
		Name:    name,
		Persona: persona,
		Notes:   sourceNotes(description, manner, speech),
		Card: Card{
			// SillyTavern's "personality" is literally a manner list — "brusque, secretive,
			// loyal" — so it lands on Manner, not on the summary.
			Manner: manner,
			// "description" is the long body. Splitting it finer would be guesswork HERE, in a
			// pure parser with no model — so it lands whole, and the same text also goes to
			// Notes, where the composer can do the splitting properly if the author asks.
			Background: description,
			Speech:     speech,
		},
	}, nil
}

// sourceNotes assembles the card's prose for the composer.
//
// Labelled, because the labels are most of the signal: handed "brusque, secretive, loyal" in a
// paragraph a model files it as background, and handed "Personality: brusque, secretive,
// loyal" it files it as manner. These are the same three fields the direct mapping uses and
// no others — everything the package drops stays dropped, notes included, since a system
// prompt smuggled in as an author's note is the same system prompt.
func sourceNotes(description, personality, speech string) string {
	var b strings.Builder
	add := func(label, body string) {
		if strings.TrimSpace(body) == "" {
			return
		}
		if b.Len() > 0 {
			b.WriteString("\n\n")
		}
		b.WriteString(label)
		b.WriteString(":\n")
		b.WriteString(body)
	}
	add("Description", description)
	add("Personality", personality)
	add("Example dialogue", speech)
	return b.String()
}

var (
	// macro matches {{char}}, {{user}}, {{original}} and every other templating token.
	macro = regexp.MustCompile(`\{\{\s*([a-zA-Z_]+)\s*\}\}`)
	// legacy is the pre-V2 spelling of the same two.
	legacy = regexp.MustCompile(`<(BOT|CHAR|USER)>`)
	// startMarker separates example dialogues. It is structure, not text.
	startMarker = regexp.MustCompile(`(?i)<\s*START\s*>`)
)

// clean substitutes what can be substituted and removes what cannot.
//
// Raw macros in a prompt are noise at best: a model handed "{{user}} walks in" has been given
// a template to fill rather than a fact, and will sometimes fill it.
func clean(s, name string) string {
	s = startMarker.ReplaceAllString(s, "\n")
	s = legacy.ReplaceAllStringFunc(s, func(m string) string {
		if strings.EqualFold(m, "<USER>") {
			return "the player"
		}
		return name
	})
	s = macro.ReplaceAllStringFunc(s, func(m string) string {
		switch strings.ToLower(strings.Trim(m, "{} ")) {
		case "char", "bot":
			return name
		case "user":
			return "the player"
		default:
			// An unknown macro is dropped rather than kept: it means nothing here, and left
			// in place it reads as a name.
			return ""
		}
	})
	return collapse(s)
}

// collapse trims each line and drops runs of blank ones, so an imported field does not arrive
// as a page of whitespace.
func collapse(s string) string {
	lines := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	out := make([]string, 0, len(lines))
	blank := true // leading blanks are dropped
	for _, line := range lines {
		line = strings.TrimRightFunc(line, unicode.IsSpace)
		if strings.TrimSpace(line) == "" {
			if blank {
				continue
			}
			blank = true
			out = append(out, "")
			continue
		}
		blank = false
		out = append(out, line)
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

// maxPersonaRunes keeps the stand-in summary to a line.
const maxPersonaRunes = 120

// firstSentence takes the opening sentence of a description, for the summary.
func firstSentence(s string) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\n", " "))
	if s == "" {
		return ""
	}
	if i := strings.IndexAny(s, ".!?"); i >= 0 && i+1 <= len(s) {
		s = strings.TrimSpace(s[:i+1])
	}
	if r := []rune(s); len(r) > maxPersonaRunes {
		s = strings.TrimSpace(string(r[:maxPersonaRunes])) + "…"
	}
	return s
}
