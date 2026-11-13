package prompt

import (
	"context"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ipg/internal/llm"
)

// TestLivePortraitLook reads a picture with the portrait call against a real vision model,
// so the prompt can be tuned on the user's own portraits. IPG_PORTRAIT is the image (JPEG or
// PNG); IPG_PORTRAIT_CARD, optional, a text file with the card's description;
// IPG_PORTRAIT_TAGS, optional, their image tags now, to be merged. It logs the
// raw answer, the kept look spliced into the card, and the tags; it fails only on errors or a
// server without vision.
//
//	IPG_LLM_URL=http://localhost:5001 IPG_PORTRAIT=rhea.jpg IPG_PORTRAIT_CARD=rhea.txt go test ./internal/prompt -run LivePortraitLook -v
func TestLivePortraitLook(t *testing.T) {
	url, pic := os.Getenv("IPG_LLM_URL"), os.Getenv("IPG_PORTRAIT")
	if url == "" || pic == "" {
		t.Skip("IPG_LLM_URL or IPG_PORTRAIT not set")
	}
	client, err := llm.New(llm.Config{BaseURL: url})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if info, err := client.Probe(ctx); err != nil || !info.Vision {
		t.Fatalf("the server reads no images (vision %v, %v)", info.Vision, err)
	}
	raw, err := os.ReadFile(pic)
	if err != nil {
		t.Fatal(err)
	}
	mime := "image/jpeg"
	if strings.EqualFold(filepath.Ext(pic), ".png") {
		mime = "image/png"
	}
	in := PortraitLookInput{Name: strings.TrimSuffix(filepath.Base(pic), filepath.Ext(pic))}
	if p := os.Getenv("IPG_PORTRAIT_CARD"); p != "" {
		card, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		in.Description = string(card)
		in.Look = LookOf(in.Description)
	}
	in.Appearance = os.Getenv("IPG_PORTRAIT_TAGS")
	msgs, grammar := BuildPortraitLook(in, "data:"+mime+";base64,"+base64.StdEncoding.EncodeToString(raw))
	temp := 0.2
	res, err := client.Chat(ctx, llm.ChatRequest{Messages: msgs, MaxTokens: PortraitLookMaxTokens,
		Samplers: llm.Samplers{Temperature: &temp}, Grammar: grammar})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("raw: %s", res.Text)
	got, err := ParsePortraitLook(res.Text, in)
	if err != nil {
		t.Fatalf("unusable answer: %v", err)
	}
	t.Logf("old look: %s", in.Look)
	t.Logf("new look: %s", got.Look)
	t.Logf("old tags: %s", in.Appearance)
	t.Logf("new tags: %s", got.Appearance)
	if in.Description != "" {
		t.Logf("card after:\n%s", SpliceLook(in.Description, got.Look))
	}
}
