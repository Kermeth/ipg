package cards

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func zipOf(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for name, data := range files {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		f.Write(data)
	}
	w.Close()
	return b.Bytes()
}

const v3WithAssets = `{"spec": "chara_card_v3", "data": {"name": "Rin", "assets": [
	{"type": "icon", "name": "main", "uri": "%s"},
	{"type": "emotion", "name": "joy", "uri": "%s"},
	{"type": "emotion", "name": "Anger", "uri": "%s"},
	{"type": "emotion", "name": "fear", "uri": "%s"}]}}`

func TestCharXCarriesItsPortraitAndExpressions(t *testing.T) {
	meta := fmt.Sprintf(v3WithAssets, "embeded://assets/icon/main.png", "embeded://assets/emotion/joy.png",
		"embedded:///assets/emotion/anger.webp", "embeded://assets/emotion/missing.png")
	data := zipOf(t, map[string][]byte{
		"card.json":                 []byte(meta),
		"assets/icon/main.png":      []byte("ICON"),
		"assets/emotion/joy.png":    []byte("JOY"),
		"assets/emotion/anger.webp": []byte("ANGER"),
	})
	c, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	if c.Name != "Rin" || string(c.Image) != "ICON" || len(c.ExpressionImages) != 2 ||
		string(c.ExpressionImages["joy"]) != "JOY" || string(c.ExpressionImages["anger"]) != "ANGER" {
		t.Errorf("card = %q image %q expressions %v", c.Name, c.Image, c.ExpressionImages)
	}
	if _, err := Parse(zipOf(t, map[string][]byte{"other.json": []byte("{}")})); !errors.Is(err, ErrNotACard) {
		t.Errorf("a ZIP with no card.json = %v", err)
	}
}

func TestPNGCarriesEmbeddedAssets(t *testing.T) {
	meta := fmt.Sprintf(v3WithAssets, "__asset:0", "__asset:1", "__asset:2", "https://img.example/fear.png")
	data := png(
		chunk("tEXt", textPayload("ccv3", b64(meta))),
		chunk("tEXt", textPayload("chara-ext-asset_:1", base64.StdEncoding.EncodeToString([]byte("JOY")))),
		chunk("tEXt", textPayload("chara-ext-asset_2", base64.StdEncoding.EncodeToString([]byte("ANGER")))),
	)
	c, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	if string(c.ExpressionImages["joy"]) != "JOY" || string(c.ExpressionImages["anger"]) != "ANGER" || c.ExpressionLinks["fear"] == "" {
		t.Errorf("images %v links %v", c.ExpressionImages, c.ExpressionLinks)
	}
	// The portrait is the picture without the text chunks.
	if bytes.Contains(c.Image, []byte("tEXt")) || !bytes.HasPrefix(c.Image, []byte(pngSignature)) {
		t.Errorf("portrait kept the text chunks")
	}
}

func TestExpressionPackReadsImagesByName(t *testing.T) {
	data := zipOf(t, map[string][]byte{
		"Rin/joy.png":            []byte("JOY"),
		"Rin/Anger.WEBP":         []byte("ANGER"),
		"__MACOSX/Rin/._joy.png": []byte("junk"),
		"Rin/.hidden.png":        []byte("junk"),
		"Rin/readme.txt":         []byte("hello"),
		"Rin/not a label!.png":   []byte("x"),
		"other/joy.png":          []byte("SECOND"),
	})
	got, skipped, err := ExpressionPack(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || string(got["joy"]) == "" || string(got["anger"]) != "ANGER" {
		t.Errorf("pack = %v", got)
	}
	if strings.Join(skipped, ",") != "not a label!.png" {
		t.Errorf("skipped = %v", skipped)
	}
	if _, _, err := ExpressionPack([]byte("hello")); !errors.Is(err, ErrNotACard) {
		t.Errorf("not a zip = %v", err)
	}
}

func TestArchivesAreBounded(t *testing.T) {
	many := map[string][]byte{}
	for i := 0; i <= maxArchiveFiles; i++ {
		many[fmt.Sprintf("x%d.png", i)] = []byte("x")
	}
	if _, _, err := ExpressionPack(zipOf(t, many)); !errors.Is(err, ErrNotACard) {
		t.Errorf("too many files = %v", err)
	}
	// An entry past MaxAsset is skipped, whatever its header says; it compresses to little.
	big := zipOf(t, map[string][]byte{"joy.png": bytes.Repeat([]byte("A"), MaxAsset+1), "fear.png": []byte("F")})
	got, _, err := ExpressionPack(big)
	if err != nil || got["joy"] != nil || string(got["fear"]) != "F" {
		t.Errorf("oversized entry: %v %v", len(got["joy"]), err)
	}
}
