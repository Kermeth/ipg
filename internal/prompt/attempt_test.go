package prompt

import (
	"strings"
	"testing"
)

func TestAttempts(t *testing.T) {
	yes := []string{
		// The line from a live session the model decided without a roll.
		"Mientras Ysolde habla, intento leer de reojo las anotaciones de su mapa sin que se dé cuenta.",
		"I try to slip the letter out of his coat without him noticing.",
		"*I sneak past the guards.*",
		"I attempt to pick the lock.",
		"Trato de convencer al guardia de que soy un mensajero.",
		"Me escabullo hacia la puerta trasera.",
		"I leap for the far ledge.",
		"*Tomás esquiva el golpe y se lanza hacia la puerta.*",
		"I lie to her about where I was last night.",
		`"I'm the harbourmaster's niece," *I lie, hoping he'll give me the room for free.*`,
	}
	no := []string{
		"I sit at the bar and order the stew.",
		"I try the stew.",
		"Me siento en la barra, dejo unas monedas y miro el mapa de Ysolde.",
		// Said aloud, not attempted.
		`"Try to keep up," I tell her, and walk on.`,
		`*Sonrío.* "Intenta no perderte."`,
		"— Intenta no perderte —le digo, y sigo andando.",
		"The attempts at small talk die out.",
		"I lie down on the bed and close my eyes.",
	}
	for _, l := range yes {
		if !Attempts(l) {
			t.Errorf("missed an attempt: %q", l)
		}
	}
	for _, l := range no {
		if Attempts(l) {
			t.Errorf("took for an attempt: %q", l)
		}
	}
}

func TestAttemptRuleNamesThePlayer(t *testing.T) {
	r := AttemptRule("Tomás")
	if !strings.Contains(r, "[[roll: Tomás |") || !strings.HasPrefix(r, "[Tomás's last line") {
		t.Errorf("rule = %q", r)
	}
}
