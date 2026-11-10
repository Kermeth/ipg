package app

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"ipg/internal/store"
)

func pngDataURL(t *testing.T, w, h int) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: 200, A: 255})
		}
	}
	var b bytes.Buffer
	png.Encode(&b, img)
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(b.Bytes())
}

func TestExpressionsAreStoredByLabel(t *testing.T) {
	f := newChatFixture(t)
	mira := f.npc(t, "Mira", "")
	ps := NewPortraitService(f.st)
	v1, err := ps.SetExpression(f.ctx, mira.ID, "Joy.PNG", pngDataURL(t, 40, 80))
	if err != nil || v1 != 1 {
		t.Fatalf("set: %d %v", v1, err)
	}
	if v2, _ := ps.SetExpression(f.ctx, mira.ID, "joy", pngDataURL(t, 40, 40)); v2 != 2 {
		t.Errorf("replacing did not bump the version: %d", v2)
	}
	ps.SetExpression(f.ctx, mira.ID, "anger", pngDataURL(t, 40, 40))
	if _, err := ps.SetExpression(f.ctx, mira.ID, "no good!", pngDataURL(t, 4, 4)); err == nil {
		t.Error("a bad label was taken")
	}
	c, _ := f.chars.Get(f.ctx, mira.ID)
	if len(c.Expressions) != 2 || c.Expressions[0] != (store.Expression{Label: "anger", Version: 1, Sprite: true}) || c.Expressions[1].Version != 2 {
		t.Errorf("expressions = %+v", c.Expressions)
	}
	if uri, _ := ps.GetExpression(f.ctx, mira.ID, "joy"); len(uri) < 30 {
		t.Errorf("get = %q", uri)
	}
	if uri, err := ps.GetExpression(f.ctx, mira.ID, "fear"); uri != "" || err != nil {
		t.Errorf("missing = %q %v", uri, err)
	}
	ps.ClearExpression(f.ctx, mira.ID, "joy")
	if c, _ := f.chars.Get(f.ctx, mira.ID); len(c.Expressions) != 1 {
		t.Errorf("after clear = %+v", c.Expressions)
	}
}

func TestTrackerPassRecordsTheMoodOfEachMessage(t *testing.T) {
	f := newChatFixture(t)
	mira := f.npc(t, "Mira", "")
	f.chat.SetPresent(f.ctx, f.world.ID, mira.ID, true)
	f.model.replies = []string{"Not you again."}
	f.chat.Send(f.ctx, f.world.ID, "Hello Mira.", mira.ID)
	f.model.picks = []string{`{"minutes": 0, "characters": [{"name": "Mira", "mood": "irritated"}], "arrived": [], "left": []}`}
	if _, err := f.chat.UpdateTrackers(f.ctx, f.world.ID); err != nil {
		t.Fatal(err)
	}
	moodOf := func() map[string]string {
		v, _ := f.chat.View(f.ctx, f.world.ID)
		out := map[string]string{}
		for _, m := range v.Messages {
			out[m.SpeakerName] = m.Mood
		}
		return out
	}
	if got := moodOf(); got["Mira"] != "irritated" {
		t.Fatalf("moods = %v", got)
	}
	// Undone with the pass.
	if _, err := f.chat.UndoTrackers(f.ctx, f.world.ID); err != nil {
		t.Fatal(err)
	}
	if got := moodOf(); got["Mira"] != "" {
		t.Errorf("after undo = %v", got)
	}
}

func TestOnlyPublicAddressesAreFetched(t *testing.T) {
	for ip, want := range map[string]bool{
		"127.0.0.1": false, "::1": false, "10.0.0.5": false, "192.168.1.20": false, "172.16.3.4": false,
		"169.254.169.254": false, "0.0.0.0": false, "fe80::1": false, "fd00::1": false,
		"100.100.1.2": false, "0.1.2.3": false, "198.18.0.9": false, "255.255.255.255": false,
		"::ffff:127.0.0.1": false, "::ffff:10.0.0.1": false, "64:ff9b::a00:1": false, "2001:db8::5": false,
		"104.18.10.10": true, "2606:4700::1": true, "::ffff:104.18.10.10": true,
	} {
		if got := publicIP(net.ParseIP(ip)); got != want {
			t.Errorf("publicIP(%s) = %v", ip, got)
		}
	}
	// A real https server on this machine is refused at the connection.
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("x")) }))
	defer srv.Close()
	if _, err := fetchImage(context.Background(), srv.URL); err == nil {
		t.Error("fetched from localhost")
	}
	if _, err := fetchImage(context.Background(), "http://example.com/a.png"); err == nil {
		t.Error("fetched over http")
	}
}

func TestFetchExpressionStoresTheLinkedImage(t *testing.T) {
	f := newChatFixture(t)
	rin := f.npc(t, "Rin", "")
	f.st.SetExpressionLinks(f.ctx, rin.ID, map[string]string{"joy": "https://img.example/joy.webp"})
	ps := NewPortraitService(f.st)
	var asked string
	ps.fetch = func(_ context.Context, link string) ([]byte, error) {
		asked = link
		raw, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(pngDataURL(t, 30, 60), "data:image/png;base64,"))
		return raw, nil
	}
	if v, err := ps.FetchExpression(f.ctx, rin.ID, "joy"); err != nil || v != 1 || asked != "https://img.example/joy.webp" {
		t.Fatalf("fetch: v %d, err %v, asked %q", v, err, asked)
	}
	if _, err := ps.FetchExpression(f.ctx, rin.ID, "anger"); err == nil {
		t.Error("fetched a label with no link")
	}
	ps.fetch = func(context.Context, string) ([]byte, error) { return []byte("<html>"), nil }
	f.st.SetExpressionLinks(f.ctx, rin.ID, map[string]string{"joy": "https://img.example/joy.webp", "fear": "https://img.example/fear.webp"})
	if _, err := ps.FetchExpression(f.ctx, rin.ID, "fear"); err == nil {
		t.Error("stored something that is not an image")
	}
	c, _ := f.chars.Get(f.ctx, rin.ID)
	if len(c.Expressions) != 1 || len(c.ExpressionLinks) != 2 {
		t.Errorf("rin = %+v %+v", c.Expressions, c.ExpressionLinks)
	}
}

func pngBytes(t *testing.T, w, h int) []byte {
	raw, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(pngDataURL(t, w, h), "data:image/png;base64,"))
	return raw
}

func zipDataURL(t *testing.T, files map[string][]byte) string {
	t.Helper()
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for name, data := range files {
		f, _ := w.Create(name)
		f.Write(data)
	}
	w.Close()
	return "data:application/zip;base64," + base64.StdEncoding.EncodeToString(b.Bytes())
}

func TestCardsAndPacksBringTheirExpressions(t *testing.T) {
	f := newChatFixture(t)
	ps := NewPortraitService(f.st)
	img := pngBytes(t, 20, 30)

	// A .charx carries its portrait and expressions; import stores them.
	charx := zipDataURL(t, map[string][]byte{
		"card.json": []byte(`{"spec": "chara_card_v3", "data": {"name": "Rin", "description": "A mage.", "assets": [
			{"type": "icon", "name": "main", "uri": "embeded://assets/main.png"},
			{"type": "emotion", "name": "joy", "uri": "embeded://assets/joy.png"},
			{"type": "emotion", "name": "anger", "uri": "embeded://assets/anger.png"},
			{"type": "emotion", "name": "fear", "uri": "https://img.example/fear.webp"}]}}`),
		"assets/main.png":  img,
		"assets/joy.png":   img,
		"assets/anger.png": []byte("not an image"),
	})
	rin, err := f.chars.Import(f.ctx, f.world.ID, charx)
	if err != nil {
		t.Fatal(err)
	}
	if !rin.HasPortrait || len(rin.Expressions) != 1 || rin.Expressions[0].Label != "joy" || rin.ExpressionLinks["fear"] == "" {
		t.Fatalf("rin = portrait %v expressions %+v links %v", rin.HasPortrait, rin.Expressions, rin.ExpressionLinks)
	}

	// A SillyTavern pack.
	res, err := ps.SetExpressionsFromZip(f.ctx, rin.ID, zipDataURL(t, map[string][]byte{
		"Rin/sadness.png": img, "Rin/joy.png": img, "Rin/bad name.png": img, "Rin/broken.png": []byte("x"),
	}))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(res.Added, ",") != "joy,sadness" || strings.Join(res.Skipped, ",") != "bad name.png,broken" {
		t.Errorf("pack = %+v", res)
	}

	// A card file read again for a character imported before.
	odo := f.npc(t, "Odo", "")
	got, err := ps.FromCard(f.ctx, odo.ID, charx)
	if err != nil || got.Links != 1 || strings.Join(got.Added, ",") != "joy" || strings.Join(got.Skipped, ",") != "anger" {
		t.Errorf("from card = %+v, %v", got, err)
	}
	// It also gives them the card's picture whole for the stage, leaving the portrait alone.
	if c, _ := f.chars.Get(f.ctx, odo.ID); !c.HasStageImage || c.HasPortrait {
		t.Errorf("odo stage %v portrait %v", c.HasStageImage, c.HasPortrait)
	}
}

func TestTheStageGetsWholePictures(t *testing.T) {
	f := newChatFixture(t)
	rin := f.npc(t, "Rin", "")
	ps := NewPortraitService(f.st)
	ps.SetExpression(f.ctx, rin.ID, "joy", pngDataURL(t, 80, 120))
	if uri, err := ps.GetSprite(f.ctx, rin.ID, "joy"); err != nil || !strings.HasPrefix(uri, "data:image/") {
		t.Errorf("sprite = %.30q, %v", uri, err)
	}
	if uri, _ := ps.GetSprite(f.ctx, rin.ID, "fear"); uri != "" {
		t.Errorf("missing sprite = %.30q", uri)
	}
	if _, err := ps.Set(f.ctx, rin.ID, pngDataURL(t, 300, 500)); err != nil {
		t.Fatal(err)
	}
	c, _ := f.chars.Get(f.ctx, rin.ID)
	if !c.HasStageImage {
		t.Error("the main picture was not kept whole")
	}
	if uri, _ := ps.GetStage(f.ctx, rin.ID); !strings.HasPrefix(uri, "data:image/") {
		t.Errorf("stage = %.30q", uri)
	}
	ps.Clear(f.ctx, rin.ID)
	if c, _ := f.chars.Get(f.ctx, rin.ID); c.HasStageImage || c.HasPortrait {
		t.Error("clearing the portrait kept the stage picture")
	}
}
