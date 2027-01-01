package prompt

import (
	"context"
	"os"
	"strings"
	"testing"

	"ipg/internal/llm"
)

// TestLiveDescribePlace checks that a description keeps what lasts of an arrival and leaves out
// the rest: the porter, the fog and the hour are not there on the next visit.
func TestLiveDescribePlace(t *testing.T) {
	url := os.Getenv("IPG_LLM_URL")
	if url == "" {
		t.Skip("IPG_LLM_URL is not set")
	}
	client, err := llm.New(llm.Config{BaseURL: url, APIKey: os.Getenv("IPG_LLM_KEY"), ChatModel: os.Getenv("IPG_LLM_MODEL")})
	if err != nil {
		t.Fatal(err)
	}
	const city = "A big modern city by the sea: glass towers, old quarters, rain and neon."
	station := []string{
		"Narrator: Fog rolls over the platform this evening, and the two iron pillars drip. Behind the cracked glass of the ticket office a porter with a brass lantern looks up. A discarded newspaper flutters past the long green bench. Greta is waiting under the station clock, soaked by the rain.",
		"Nora: I wave to Greta and sit down on the bench.",
	}
	for _, x := range []struct {
		name       string
		in         DescribePlaceInput
		want, gone []string
	}{
		{"story", DescribePlaceInput{Place: "Train Station", Story: station},
			[]string{"ticket office", "bench", "clock"}, []string{"fog", "evening", "newspaper", "lantern", "greta", "nora", " you "}},
		{"rework", DescribePlaceInput{Place: "Train Station", Description: "An old station with a tin roof and one platform.", Story: station, Wish: "add a small coffee stand"},
			[]string{"tin roof", "coffee"}, []string{"newspaper", "greta", " you "}},
		{"bare", DescribePlaceInput{Place: "Laundry Room", Holder: "Harbour View Flats", HolderAbout: "A tired block of rented flats."},
			nil, []string{" you "}},
		{"spanish", DescribePlaceInput{Place: "Estación", Story: []string{"Narrador: La niebla cubre el andén esta noche. Tras el cristal roto de la taquilla, un mozo levanta la vista. Hay un banco verde bajo el reloj de la estación."}},
			[]string{"taquilla", "reloj"}, []string{"niebla", "noche", "mozo"}},
	} {
		x.in.WorldName, x.in.WorldDescription, x.in.People = "Test", city, []string{"Nora", "Greta"}
		msgs, grammar := BuildDescribePlace(x.in)
		for range 2 {
			temp := 0.6
			res, err := client.Chat(context.Background(), llm.ChatRequest{Messages: msgs, MaxTokens: DescribePlaceMaxTokens,
				Samplers: llm.Samplers{Temperature: &temp}, Grammar: grammar})
			if err != nil {
				t.Fatal(err)
			}
			got, err := ParseDescribePlace(res.Text, x.in)
			if err != nil {
				t.Errorf("%s: %v: %s", x.name, err, res.Text)
				continue
			}
			t.Logf("%s: %s | %v | %v", x.name, got.Description, got.Indoors, got.Spots)
			low := " " + strings.ToLower(got.Description+" "+strings.Join(got.Spots, " ")) + " "
			for _, w := range x.want {
				if !strings.Contains(low, w) {
					t.Errorf("%s: no %q", x.name, w)
				}
			}
			for _, w := range x.gone {
				if strings.Contains(low, w) {
					t.Errorf("%s: has %q", x.name, w)
				}
			}
		}
	}
}
