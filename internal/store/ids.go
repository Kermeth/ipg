package store

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"fmt"
)

// ID prefixes. Prefixing keeps ids self-describing in logs and prompts, which matters when
// an agent echoes an entity id back and it has to be recognisable at a glance.
const (
	prefixCampaign  = "cmp"
	prefixCharacter = "chr"
	prefixTag       = "tag"
	prefixScene     = "scn"
	prefixTurn      = "trn"
	prefixFact      = "fct"
	prefixEpisode   = "epi"
	prefixRule      = "rul"
	prefixFaction   = "fac"
	prefixProposal  = "prp"
	// The three things a proposal can become. Declared together with it, because a prefix is
	// only self-describing if it was chosen before the first row rather than after.
	prefixPlace     = "plc"
	prefixItem      = "itm"
	prefixObjective = "obj"
	prefixThreat    = "thr"
	// The campaign's spine and the stages it moves through. A separate prefix from a plan's
	// step, because the two are different lifetimes — a stage is authored canon and a step is
	// spent within a scene — and a log line that cannot tell them apart is a log line.
	prefixArc      = "arc"
	prefixArcStage = "stg"
	// A scene's plan, its steps and the log of what happened to it.
	prefixPlan    = "pln"
	prefixStep    = "stp"
	prefixPlanLog = "plg"
	// A check that has been asked for and not yet rolled. One row at a time per campaign, so
	// the id is never seen by anybody — but it is prefixed anyway, because a bare hex string in
	// a log is the one thing this list exists to prevent.
	prefixPending = "pnd"
)

// newID returns a random, prefixed identifier such as "cmp_9f2c1a7b40de".
func newID(prefix string) (string, error) {
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("generating id: %w", err)
	}
	return prefix + "_" + hex.EncodeToString(b[:]), nil
}

// newSeed returns a random campaign seed. Together with the turn index this determines every
// roll in the campaign, so it must be unpredictable but is stored in the clear.
func newSeed() (uint64, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return 0, fmt.Errorf("generating seed: %w", err)
	}
	return binary.LittleEndian.Uint64(b[:]), nil
}
