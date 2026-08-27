package agents

// nearnessWords is a threat's clock rendered for a model, and it is coarse for the reason every
// other ladder here is.
//
// Words rather than the count, exactly as ProgressWord and the disposition bands and the roll's
// verdict are words: "almost here" drives prose and "4 of 6" invites arithmetic on a story. The
// count is real and the player sees it — a person reading their own engine is what Roll.svelte
// is for — but no prompt ever does.
//
// Four rungs against a clock that may hold anywhere from MinSegments to MaxSegments, so this is
// a band rather than an index. That is deliberate: a six-segment threat and a twelve-segment one
// at the same fraction are the same distance away in the fiction, and a model told "segment 7"
// would have to know how long the clock was to make anything of it.
var nearnessWords = [...]string{"far off", "closer", "close", "almost here"}

// NearnessWord renders how close a threat is, from a filled count and the size of its clock.
//
// A filled clock is "here" rather than a fourth rung: something that has arrived is not a
// distance any more, and the word has to read differently from "almost here" or the opening
// beat has no way to tell them apart.
func NearnessWord(filled, segments int) string {
	if segments <= 0 {
		segments = 1
	}
	if filled < 0 {
		filled = 0
	}
	if filled >= segments {
		return "here"
	}
	// Banded by fraction, floor'd, so the top band is only reached in the last quarter of the
	// clock however long it is. Integer arithmetic rather than floats: the bands are four and
	// the inputs are small, and a rounding difference between platforms in something a prompt
	// reads is a campaign that plays differently on another machine.
	band := filled * len(nearnessWords) / segments
	if band >= len(nearnessWords) {
		band = len(nearnessWords) - 1
	}
	return nearnessWords[band]
}
