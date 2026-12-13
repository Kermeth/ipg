package prompt

import "testing"

func TestTrimIncomplete(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		// Spanish narration and dialogue cut mid-sentence.
		{"*Mira deja la taza sobre la mesa.* —No pienso decírtelo —dice ella, y se levanta para", "*Mira deja la taza sobre la mesa.*"},
		{"—¿Vienes o no? —pregunta Odo—. Te espero en el muelle cuando", "—¿Vienes o no? —pregunta Odo—."},
		// An open narration span or quote is closed.
		{"*Ella camina hacia la puerta. Se detiene y mira", "*Ella camina hacia la puerta.*"},
		{"*He turns.* \"Fine. I will go, but only if", "*He turns.* \"Fine.\""},
		{"«Ya voy. Espera que", "«Ya voy.»"},
		{"“Hold on. I need", "“Hold on.”"},
		// A line break ends a sentence too.
		{"*She nods*\n\nThe door opens and", "*She nods*"},
		// Numbers and abbreviations are not ends.
		{"It costs 3.5 coins. She pays 2.5 and", "It costs 3.5 coins."},
		// A finished reply and one with no whole sentence are kept.
		{"She leaves. *The door shuts.*", "She leaves. *The door shuts.*"},
		{"She walks on and on without", "She walks on and on without"},
		{"Done!  \n", "Done!"},
	} {
		if got := TrimIncomplete(c.in); got != c.want {
			t.Errorf("TrimIncomplete(%q)\n got %q\nwant %q", c.in, got, c.want)
		}
	}
}

// Only a reply that ran out of tokens is trimmed, and never one that asked for a roll.
func TestFinishReplyTrimsOnlyACutReply(t *testing.T) {
	raw := "*Mira se levanta.* —Vámonos de aquí antes de que"
	if got := FinishReply(raw, ReplyInput{Writer: "Mira"}).Text; got != raw {
		t.Errorf("an uncut reply was trimmed: %q", got)
	}
	if got := FinishReply(raw, ReplyInput{Writer: "Mira", Cut: true}).Text; got != "*Mira se levanta.*" {
		t.Errorf("a cut reply: %q", got)
	}
	if got := FinishReply(" y entonces se va. Pero", ReplyInput{Continue: true, Cut: true, Rolls: true}).Text; got != " y entonces se va." {
		t.Errorf("a cut continuation: %q", got)
	}
	rolled := FinishReply("Mira draws her knife and lunges at", ReplyInput{Writer: "Mira", Cut: true, Rolls: true})
	if rolled.Text != "Mira draws her knife and lunges at" {
		t.Errorf("a reply with no whole sentence lost text: %q", rolled.Text)
	}
}
