package cards

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"testing"
)

// pngWith is a PNG signature, the given text chunks and IEND: enough for the chunk walk.
func pngWith(texts ...[2]string) []byte {
	var b bytes.Buffer
	b.WriteString(pngSignature)
	chunk := func(kind string, payload []byte) {
		_ = binary.Write(&b, binary.BigEndian, uint32(len(payload)))
		b.WriteString(kind)
		b.Write(payload)
		_ = binary.Write(&b, binary.BigEndian, crc32.ChecksumIEEE(append([]byte(kind), payload...)))
	}
	chunk("IHDR", make([]byte, 13))
	for _, t := range texts {
		chunk("tEXt", append([]byte(t[0]+"\x00"), t[1]...))
	}
	chunk("IEND", nil)
	return b.Bytes()
}

func TestImagePromptReadsInvokeAndForge(t *testing.T) {
	invoke := pngWith([2]string{"invokeai_metadata", `{"positive_prompt": "safe, 1girl, angry, frown, clenched teeth", "seed": 7}`})
	if got := ImagePrompt(invoke); got != "safe, 1girl, angry, frown, clenched teeth" {
		t.Errorf("invoke: %q", got)
	}
	forge := pngWith([2]string{"parameters", "1boy, smile\nNegative prompt: worst quality\nSteps: 20"})
	if got := ImagePrompt(forge); got != "1boy, smile" {
		t.Errorf("forge: %q", got)
	}
	if got := ImagePrompt(pngWith([2]string{"Comment", "hello"})); got != "" {
		t.Errorf("no prompt: %q", got)
	}
	if got := ImagePrompt([]byte("not a png")); got != "" {
		t.Errorf("not a png: %q", got)
	}
	// A chunk claiming more than the file holds stops the walk.
	bad := pngWith([2]string{"parameters", "x"})
	binary.BigEndian.PutUint32(bad[len(pngSignature)+25:], 1<<30)
	if got := ImagePrompt(bad); got != "" {
		t.Errorf("hostile: %q", got)
	}
}
