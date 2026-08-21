package main

import (
	"ipg/internal/memory"
	"ipg/internal/store"
)

// memoryCard converts a stored card into the shape the renderer takes.
//
// The two structs are deliberately separate rather than shared: internal/memory is pure and
// knows nothing about SQLite, and internal/store knows nothing about token budgets. This
// four-line copy is what keeps that true, and it is the only place the two shapes meet.
func memoryCard(c store.Card) memory.Card {
	return memory.Card{
		Appearance:    c.Appearance,
		Manner:        c.Manner,
		Background:    c.Background,
		Beliefs:       c.Beliefs,
		Fears:         c.Fears,
		Relationships: c.Relationships,
		Secrets:       c.Secrets,
		Speech:        c.Speech,
	}
}

// storeCard is the reverse, for the authoring path.
func storeCard(c memory.Card) store.Card {
	return store.Card{
		Appearance:    c.Appearance,
		Manner:        c.Manner,
		Background:    c.Background,
		Beliefs:       c.Beliefs,
		Fears:         c.Fears,
		Relationships: c.Relationships,
		Secrets:       c.Secrets,
		Speech:        c.Speech,
	}
}
