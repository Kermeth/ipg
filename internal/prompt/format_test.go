package prompt

import "testing"

func TestFormatProse(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"plain paragraph", "The rain does not stop.", "*The rain does not stop.*"},
		{"already formatted", `*He steps back.* "Who sent you?"`, `*He steps back.* "Who sent you?"`},
		{"one span per paragraph",
			"The boar snorts.\n\nFootsteps crunch nearby.",
			"*The boar snorts.*\n\n*Footsteps crunch nearby.*"},
		{"narration around speech",
			`He plants the axe. "Call me Bram." He wipes his cheek.`,
			`*He plants the axe.* "Call me Bram." *He wipes his cheek.*`},
		{"dialogue tag between quotes", `"Hi," he says, "come in."`, `"Hi," *he says,* "come in."`},
		{"bare punctuation stays", `"Stop." "I mean it."`, `"Stop." "I mean it."`},
		{"emphasis joins its sentence", "The man is *very* tall.", "*The man is very tall.*"},
		{"unclosed opener", "*She turns away.", "*She turns away.*"},
		{"bold is one marker", `**He waits.** "Well?"`, `*He waits.* "Well?"`},
		{"curly quotes", "“Who sent you?” She frowns.", "“Who sent you?” *She frowns.*"},
		{"action across paragraphs", "*He waits.\n\nThe rain falls.*", "*He waits.*\n\n*The rain falls.*"},
		{"speech inside an action is lifted out",
			`*He says "no" and leaves.*`,
			`*He says* "no" *and leaves.*`},
		{"speech opening an action", `*"Hi," he says.*`, `"Hi," *he says.*`},
		{"speech closing an action", `*She whispers, "Run."*`, `*She whispers,* "Run."`},
		{"punctuation after lifted speech stays bare", `*He says "no".*`, `*He says* "no".`},
		{"curly speech inside an action", "*He mutters “fine” and sits.*", "*He mutters* “fine” *and sits.*"},
		{"unclosed quote inside an action stays narration", `*He says "no and leaves.*`, `*He says "no and leaves.*`},
		{"several lines in one span, with speech",
			"*He nods.\nThen, \"Go.\"*",
			"*He nods.*\n*Then,* \"Go.\""},
		{"roll line untouched",
			"He swings.\n\n[🎲 Bram: attack · 9]\n\nThe blade bites.",
			"*He swings.*\n\n[🎲 Bram: attack · 9]\n\n*The blade bites.*"},
		{"mixed paragraph from Aden",
			"The man does not watch it leave.\n\n*He lets out a huff.* \"Names are expensive.\"",
			"*The man does not watch it leave.*\n\n*He lets out a huff.* \"Names are expensive.\""},
		{"empty", "", ""},
		{"spanish dialogue with an aside",
			"—Hola —dijo Juan—. ¿Vienes?",
			"—Hola —*dijo Juan*—. ¿Vienes?"},
		{"spanish aside to the end of the line",
			"—No lo sé —respondió ella, encogiéndose de hombros.",
			"—No lo sé —*respondió ella, encogiéndose de hombros.*"},
		{"spanish dialogue alone", "—¡Corre!", "—¡Corre!"},
		{"spanish dialogue between narration",
			"La puerta cruje.\n\n—¿Quién anda ahí? —pregunta Odo.\n\nNadie responde.",
			"*La puerta cruje.*\n\n—¿Quién anda ahí? —*pregunta Odo.*\n\n*Nadie responde.*"},
		{"spanish aside the model wrapped whole",
			"—Hola *—dijo Juan—.* ¿Vienes?",
			"—Hola *—dijo Juan—.* ¿Vienes?"},
		{"an action inside spanish speech", "—Ya voy *suspira* pesado.", "—Ya voy *suspira* pesado."},
		{"spanish dialogue in spaced en dashes",
			"– Vete – gruñe Odo –, ahora.",
			"– Vete – *gruñe Odo* –, ahora."},
		{"a dash before punctuation is not an aside", "—Espera —. ¿Lo oyes?", "—Espera —. ¿Lo oyes?"},
		{"a dash inside narration is not dialogue", "He paused —then left.", "*He paused —then left.*"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := FormatProse(c.in)
			if got != c.want {
				t.Fatalf("FormatProse(%q)\n got %q\nwant %q", c.in, got, c.want)
			}
			if again := FormatProse(got); again != got {
				t.Fatalf("not idempotent: %q -> %q", got, again)
			}
		})
	}
}
