// Package cards reads a SillyTavern character card (V1, V2 or V3, as .json or inside a PNG).
//
// It is the only place in the project that parses a file somebody else wrote, and it is
// treated accordingly: every length is bounded before anything is allocated.
//
// The card's own fields come back as SillyTavern names them, because this app is a
// SillyTavern-style client and its prompt builder understands them directly. Two fields are
// kept but QUARANTINED: `system_prompt` and `post_history_instructions` exist to override the
// app's own instructions, so they are returned separately and the prompt builder only uses
// them when the user switches that on for the character (default off). `character_book` is
// returned raw for a later, reviewed lorebook import; it never reaches a prompt on its own.
// `tags`, `creator_notes` and `extensions` are dropped.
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
	"net/url"
	"regexp"
	"sort"
	"strings"
	"unicode"
)

// ErrNotACard means the bytes are neither a card nor a PNG carrying one.
var ErrNotACard = errors.New("not a character card")

// Limits. A card is a file downloaded from a stranger, so every one of these is checked
// before the allocation it guards, not after.
const (
	// MaxInput bounds the whole file: generous for a card with its expression images in it
	// (a V3 PNG or a .charx). Each image inside is bounded again by MaxAsset.
	MaxInput = 64 << 20
	// maxChunk bounds one PNG chunk's declared length. A four-byte length field can claim
	// 4 GiB, and a truncated file will.
	maxChunk = 8 << 20
	// maxChunks bounds how far into a file we look for the text. A card's metadata is near
	// the front; anything scanning past this is not a card, it is a denial of service.
	maxChunks = 512
	// maxJSON bounds the decoded metadata, including anything a zlib stream expands to.
	maxJSON = 4 << 20
)

// Field caps. Generous for real cards; a field past them is truncated, not refused.
const (
	maxField     = 32 << 10 // runes per text field
	maxGreetings = 32
	maxBookBytes = 1 << 20
	// MaxExpressionLinks caps the expression links kept; SillyTavern's set is 28.
	MaxExpressionLinks = 40
	maxLinkBytes       = 2048
)

// Card is one imported character, in SillyTavern's own terms. Macros such as {{char}} and
// {{user}} are kept: the prompt builder resolves them at send time.
type Card struct {
	Name               string
	Description        string
	Personality        string
	Scenario           string
	FirstMes           string
	AlternateGreetings []string
	MesExample         string
	// Quarantined: see the package comment.
	SystemPrompt            string
	PostHistoryInstructions string
	// CharacterBook is the embedded lorebook as raw JSON, or nil.
	CharacterBook []byte
	// Image is the PNG the card travelled in, for the portrait. Nil for a bare .json.
	Image []byte
	// ExpressionLinks are expression portraits the card points at (label -> https URL), from
	// Chub's expressions extension or V3 "emotion" assets. Only links: nothing is fetched here.
	ExpressionLinks map[string]string
	// ExpressionImages are expression images the card carries itself (label -> image bytes,
	// not yet decoded): V3 emotion assets embedded in a PNG or a .charx.
	ExpressionImages map[string][]byte
	// assets is the V3 asset list, resolved against the file the card came in.
	assets []assetRef
}

// Parse reads a SillyTavern card from a .json file or from a PNG carrying one.
func Parse(data []byte) (Card, error) {
	if len(data) == 0 {
		return Card{}, ErrNotACard
	}
	if len(data) > MaxInput {
		return Card{}, fmt.Errorf("%w: %d bytes is over the %d limit", ErrNotACard, len(data), MaxInput)
	}

	if bytes.HasPrefix(data, []byte(zipSignature)) {
		return fromCharX(data)
	}
	if bytes.HasPrefix(data, []byte(pngSignature)) {
		meta, chunks, err := pngMetadata(data)
		if err != nil {
			return Card{}, err
		}
		card, err := fromJSON(meta)
		if err != nil {
			return Card{}, err
		}
		card.Image = data
		if len(chunks) > 0 {
			// The picture alone: embedded assets would push the file past a portrait's limit.
			card.Image = withoutText(data)
			card.resolveAssets(pngAssetFinder(chunks))
		}
		return card, nil
	}
	return fromJSON(data)
}

const pngSignature = "\x89PNG\r\n\x1a\n"

// pngMetadata walks the chunk stream by hand and returns the decoded card JSON, and the raw
// (base64) embedded asset chunks by key, at most maxAssetChunks.
//
// By hand rather than by decoding the image: the metadata is what is wanted, and decoding a
// hostile PNG to reach a text chunk would expand it to pixels first.
func pngMetadata(data []byte) ([]byte, map[string][]byte, error) {
	rest := data[len(pngSignature):]

	// Two keywords, in preference order. ccv3 is the newer spec and, when both are present,
	// the more complete of the two.
	var found = map[string][]byte{}
	assets := map[string][]byte{}

	for chunks := 0; chunks < maxChunks && len(rest) >= 8; chunks++ {
		length := binary.BigEndian.Uint32(rest[:4])
		if length > maxChunk {
			return nil, nil, fmt.Errorf("%w: chunk declares %d bytes", ErrNotACard, length)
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
			if key, ok := strings.CutPrefix(keyword, assetChunkKey); ok && len(assets) < maxAssetChunks {
				assets[strings.TrimPrefix(key, ":")] = text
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
				return nil, nil, err
			}
			return decoded, assets, nil
		}
	}
	return nil, nil, fmt.Errorf("%w: the image carries no character data", ErrNotACard)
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

// spec covers V1, V2 and V3 in one shape. Fields nobody decodes cannot surprise anybody.
type spec struct {
	Name                    string          `json:"name"`
	Description             string          `json:"description"`
	Personality             string          `json:"personality"`
	Scenario                string          `json:"scenario"`
	FirstMes                string          `json:"first_mes"`
	AlternateGreetings      []string        `json:"alternate_greetings"`
	MesExample              string          `json:"mes_example"`
	SystemPrompt            string          `json:"system_prompt"`
	PostHistoryInstructions string          `json:"post_history_instructions"`
	CharacterBook           json.RawMessage `json:"character_book"`
	// Read apart and tolerantly: a malformed extension must never cost the card.
	Extensions json.RawMessage `json:"extensions"`
	Assets     json.RawMessage `json:"assets"`
}

// fromJSON maps a card of any version.
//
// V2 and V3 wrap the character in "data"; V1 is flat. Detected by shape rather than by the
// declared spec version, since the version string is frequently wrong and the shape is not.
func fromJSON(data []byte) (Card, error) {
	if len(data) > maxJSON {
		return Card{}, fmt.Errorf("%w: %d bytes of metadata", ErrNotACard, len(data))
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
		return Card{}, fmt.Errorf("%w: %v", ErrNotACard, err)
	}
	name := strings.TrimSpace(collapse(raw.Name))
	if name == "" {
		return Card{}, fmt.Errorf("%w: no name", ErrNotACard)
	}
	if r := []rune(name); len(r) > 120 {
		name = string(r[:120])
	}

	c := Card{
		Name:                    name,
		Description:             field(raw.Description),
		Personality:             field(raw.Personality),
		Scenario:                field(raw.Scenario),
		FirstMes:                field(raw.FirstMes),
		MesExample:              field(raw.MesExample),
		SystemPrompt:            field(raw.SystemPrompt),
		PostHistoryInstructions: field(raw.PostHistoryInstructions),
		AlternateGreetings:      []string{},
	}
	for _, g := range raw.AlternateGreetings {
		if len(c.AlternateGreetings) == maxGreetings {
			break
		}
		if g = field(g); g != "" {
			c.AlternateGreetings = append(c.AlternateGreetings, g)
		}
	}
	if book := bytes.TrimSpace(raw.CharacterBook); len(book) > 0 && len(book) <= maxBookBytes && !bytes.Equal(book, []byte("null")) {
		c.CharacterBook = append([]byte(nil), book...)
	}
	c.ExpressionLinks = expressionLinks(raw.Extensions, raw.Assets)
	c.assets = assetRefs(raw.Assets)
	return c, nil
}

// expressionLinks gathers the expression images a card points at: Chub's
// extensions.chub.expressions.expressions (label -> URL) and V3 assets of type "emotion"
// (name, uri). Only https links with a clean label are kept, at most MaxExpressionLinks;
// anything unreadable is skipped, never an error.
func expressionLinks(extensions, assets json.RawMessage) map[string]string {
	out := map[string]string{}
	add := func(label, link string) {
		label, link = ExpressionLabel(label), strings.TrimSpace(link)
		if label == "" || len(out) >= MaxExpressionLinks || len(link) > maxLinkBytes {
			return
		}
		if u, err := url.Parse(link); err != nil || u.Scheme != "https" || u.Host == "" {
			return
		}
		if _, seen := out[label]; !seen {
			out[label] = link
		}
	}
	var ext struct {
		Chub struct {
			Expressions struct {
				Expressions map[string]json.RawMessage `json:"expressions"`
			} `json:"expressions"`
		} `json:"chub"`
	}
	if json.Unmarshal(extensions, &ext) == nil {
		labels := make([]string, 0, len(ext.Chub.Expressions.Expressions))
		for l := range ext.Chub.Expressions.Expressions {
			labels = append(labels, l)
		}
		sort.Strings(labels)
		for _, l := range labels {
			var link string
			if json.Unmarshal(ext.Chub.Expressions.Expressions[l], &link) == nil {
				add(l, link)
			}
		}
	}
	var list []json.RawMessage
	if json.Unmarshal(assets, &list) == nil {
		for _, raw := range list {
			var a struct {
				Type string `json:"type"`
				Name string `json:"name"`
				URI  string `json:"uri"`
			}
			if json.Unmarshal(raw, &a) == nil && a.Type == "emotion" {
				add(a.Name, a.URI)
			}
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// ExpressionLabel is an expression's label as stored: lower case, letters, digits, '_' and
// '-', at most 24 characters; anything else is "".
func ExpressionLabel(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" || len(s) > 24 {
		return ""
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_' || r == '-') {
			return ""
		}
	}
	return s
}

// legacy is the pre-V2 spelling of the {{char}} and {{user}} macros.
var legacy = regexp.MustCompile(`(?i)<(BOT|CHAR|USER)>`)

// field normalises one text field: legacy macros to modern ones, whitespace collapsed, and a
// hard cap on length.
func field(s string) string {
	s = legacy.ReplaceAllStringFunc(s, func(m string) string {
		if strings.EqualFold(m, "<USER>") {
			return "{{user}}"
		}
		return "{{char}}"
	})
	s = collapse(s)
	if r := []rune(s); len(r) > maxField {
		s = string(r[:maxField])
	}
	return s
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
