package cards

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"strings"
)

// maxImagePrompt bounds the prompt read back from an image.
const maxImagePrompt = 8 << 10

// ImagePrompt returns the prompt an image tool wrote into a PNG it made, or "" when there is
// none: InvokeAI's "invokeai_metadata" (JSON, positive_prompt) or the "parameters" text of
// A1111 and Forge (the prompt runs up to "Negative prompt:"). The chunks are walked by hand
// under the same bounds as a card's, never by decoding the image.
func ImagePrompt(data []byte) string {
	if len(data) > MaxInput || !bytes.HasPrefix(data, []byte(pngSignature)) {
		return ""
	}
	rest := data[len(pngSignature):]
	for chunks := 0; chunks < maxChunks && len(rest) >= 8; chunks++ {
		length := binary.BigEndian.Uint32(rest[:4])
		kind := string(rest[4:8])
		if length > maxChunk || uint64(len(rest)) < 8+uint64(length)+4 || kind == "IEND" {
			return ""
		}
		payload := rest[8 : 8+length]
		rest = rest[8+length+4:]
		if kind != "tEXt" && kind != "iTXt" && kind != "zTXt" {
			continue
		}
		keyword, text, err := textChunk(kind, payload)
		if err != nil {
			continue
		}
		var p string
		switch keyword {
		case "invokeai_metadata":
			var meta struct {
				Positive string `json:"positive_prompt"`
			}
			if json.Unmarshal(text, &meta) == nil {
				p = meta.Positive
			}
		case "parameters":
			p, _, _ = strings.Cut(string(text), "Negative prompt:")
		}
		if p = strings.TrimSpace(p); p != "" {
			if len(p) > maxImagePrompt {
				p = p[:maxImagePrompt]
			}
			return p
		}
	}
	return ""
}
