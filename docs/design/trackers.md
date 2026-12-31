# Trackers: time, presence, clothes, threads, positions, spots

Design rules moved out of the root `CLAUDE.md`, which keeps one line for each and
points here. `<config>` is the app's config folder (`%APPDATA%\ipg` on Windows,
`~/.config/ipg` on Linux). Plans under `~/.claude/plans/` live on the Windows machine only.

- **Trackers are deltas applied by Go, and the latest pass is undoable.** After Send,
  Regenerate, Continue, Swipe, Edit and Delete, `scheduleBackground` runs a grammar-constrained call
  over the oldest unread story lines after `worlds.tracked_idx`. `StoryAfter` skips journeys
  and hidden messages and reads at most `prompt.TrackerNewLines` plus one lookahead,
  even when the backlog is older than the loaded chat. A pass stays within one scene.
  An idle run may do one extra pass to catch up. The manual button does one pass
  per click and reports the remaining unread count. Each batch has its own activity
  entry and undo record. A failed or interrupted batch stays unread.
  Earlier batches use the cast present during those lines and cannot move today's
  cast or stamp positions. An ended scene cannot advance today's clock.
  A thread last touched after the batch stays out of that pass.
  `prompt.ParseTracker` drops names that cannot be in each list, clamps every value
  and discards disabled kinds; `applyPass` writes `character_state`, the clock and presence,
  and records a `tracker_updates` row with a snapshot of what it overwrote. **Every pass
  records a row, even an empty one**, so `retrack` can undo the latest pass when a message
  it read changes. The snapshot's `ReadIDs` includes each new line the pass saw. Older
  snapshots identify only the last message via `TrackerUpdate.MessageID`. Time and
  presence are undone from the delta, states from the snapshot. An absolute
  [clock setting](world.md) supersedes earlier time deltas, including on undo.
  A pre-empted pass applies nothing and the next one rereads what it missed.
  The prompt gets the state through the `trackers` marker under
  `prompt.StoryStateHeader`.
  **A failed revision leaves the original reply and its effects intact.** Regenerate uses
  `Store.Preview` to read the scene and threads with the old reply's effects undone, then
  rolls back before any model calls. Continue reads the current scene. Both stage the new
  text and any NPC roll narration in memory. An explicit Stop keeps partial prose, while
  a provider error discards it. `revise` commits the message change, pending roll, tracker
  undo, map changes and memory invalidation together. Only then are updates announced.
  Applying a tracker pass also commits its changes, read cursor and undo record together.
  **Corrections made in the tracker panel survive undo and catch-up.** Migration 034
  adds `edited_from` to `character_state` and `threads`. Each changed field records the
  next message counter. A position and its spot count as one field, as do an outfit and
  its garments. The inventory is one list. A thread is one entry. A pass ends before
  crossing a correction, even across a gap in the transcript. Older passes omit the
  corrected fields from their requests, discard proposed changes to them and retain the
  current values during undo. A later turn can change them normally. Rewriting an old
  line keeps its index and respects the same correction. The boundaries travel in
  world archives and stay out of story text, undo snapshots and the screen's data.
  Existing rows start at zero because the origin of earlier edits is unknown.
  An inventory records what someone carries. It gives no proof of ownership or
  visibility to another person.
  **Off KoboldCpp the grammar binds nothing**, and a hosted model (Gemma 4 on OpenRouter)
  wrote every person's changes without `"name"`, so all were dropped. When the server is not
  KoboldCpp, `TrackerInput.Shape` adds the exact answer shape with the pass's own names and
  ids (`trackerShape`); KoboldCpp's prompt is unchanged. Extraction and meanwhile do the
  same, and parse leniently (`prompt/loose.go`; meanwhile once got moves as
  `{"Odo": "Harbour"}`). The arc pass does too (`arcShape`, and `ArcMaxTokensPerShaped`,
  since indented JSON with cites ran out at 170 a person); its parser reads a bare list,
  nameless entries by position, plain-string items with inline cites "(E3, E5)", and a tag's
  kind from the roll it cites, while every guard still holds. The card tidy and conceive
  (also Flesh out) state their shape too (`cardShapeRule`): told "- strengths and weaknesses:
  ...", Gemma made one key of it, and wrote past episodes under "story"; `ParseTidy` and
  `Past` read both. Measured fine with no change: summaries, the speaker pick, opening setup,
  scene ideas and wish, split, places, sparks, draft, rework, lore match. The vision calls
  are not measured off KoboldCpp.
- **Clothes are tracked garment by garment, and the outfit phrase is derived from them**
  (M18b; `prompt/garments.go`, `app/garments.go`, `character_state.garments` and
  `garments_scene`). Each garment is `{item, state, where}` with state `worn`, `open` (on but
  undone, pushed aside) or `off` (where it is now). The tracker pass (kind `Wardrobe`) reports
  `clothes`, only the garments that changed (a grammar enum for the state; `prompt.Clothes`
  decodes leniently, so one wrong entry or a sentence never loses the answer, and a shape
  placeholder "..." is dropped); `ApplyClothes` matches names loosely (`garmentIndex`: "shirt"
  is the "linen shirt"), adds unknown ones, and `withGarments` writes the list, its scene and
  `Outfit = OutfitPhrase` (what is still on), so image prompts and seeding keep reading
  `outfit`. An older answer's whole `outfit` is still applied, split by `SplitOutfit`.
  **An "off" or "open" garment holds for the scene it changed in** (`garments_scene`, remapped
  by the archive; `VisibleGarments`): a later scene forgets the shirt on the floor and does an
  open one up again, without a write, like positions. The outfit phrase is read the same way
  (`visibleOutfit`, for the prompt, the Trackers tab and image prompts); the stored phrase is
  only respelt when an open garment from another scene changes it. A state with no garments yet (a card's outfit, an older world) is split from
  the phrase when read (`promptGarments`), so nothing is migrated. Undo needs nothing new (the
  snapshot holds the whole state). **The prompt carries every garment** (the user's decision):
  in the trackers block ("wearing: …; taken off: shirt (on the floor)"), but while anyone's
  clothes are changing (`DressLines`: something open or off) the block moves to depth 0 with
  the positions (`DressHeader`) and the trackers block leaves clothes out. Hand edits
  (`StateInput.Garments`, the Trackers tab's garment rows) are not passes. `TestLiveGarments`
  measures the pass (grammar and shape).
- **Open threads are story hooks the player knows of, kept by the tracker pass** (`threads`
  table, `app/threads.go`, `prompt/threads.go`). They are rumours, promises, mysteries and threats, not
  quests. The tracker pass (kind `Threads`) sees open ones as `T1..` and unheard seeds as
  `S1..`, and its delta may open up to `prompt.MaxOpenedPerPass`, note, resolve or fade,
  or mark a seed `heard` (seed → open). `ParseTracker` maps ids back to app ids and drops
  openings that repeat a listed thread (`SimilarThread`). Past `MaxOpenThreads`, the thread
  touched longest ago fades. All of it is in the pass's snapshot (`Threads`,
  `OpenedThreads`), so `retrack`/undo restores it like the rest. Narration gets up to
  `PromptThreads` open threads (the current place's first) and one seed. Player impersonation
  gets the open threads alone. NPCs rely on witnessed events and dialogue because journal
  entries have no witnesses. See [knowledge by writer](knowledge-scope.md). These hooks go
  under `ThreadsHeader` in the `trackers` marker.
  **Seeds** come from the meanwhile pass: while fewer than `SeedBelow` threads are open and
  `TrackerOptions.Seeds` is on, an ordinary update also asks for one `rumour`
  (it can run with nobody away). A new seed replaces any unheard one. A [private
  action](offstage.md) leaves that seed alone. With NPCs in the request, Go checks
  the proposed rumour against open threads without including their text in the prompt. Hand edits (`AddThread`, `SaveThread`,
  `SetThreadStatus`, `DeleteThread`) are not passes and are never undone.
- **Positions are tracker state that hold for one presence** (`character_state.position`,
  kind `Positions`). The pass writes a short phrase (spot, posture, who they are beside) per
  person, and may position someone in the same pass they arrive (`pname` covers the absent
  while Presence is on). Each position records the scene and the message counter it was set
  at; `visiblePosition` shows it only in that scene and only if set at or after the person's
  current `scene_presence.joined_idx`. So leaving and coming back later, or Travel, hide a
  stale position **without any write**, and presence undo needs no position bookkeeping. The
  player has no presence row, so theirs holds for the scene. Positions change nearly every
  reply, so the story prompt gets them at depth 0 with the `charAnchor` (`Input.Positions`,
  `PositionsHeader`; "the newest lines win", because the pass lags one reply), also for the
  narrator with no carded company and for impersonation; with the anchor switched off they go
  to the `trackers` block. `TrackerBlock` never repeats them. A hand edit that leaves the
  shown position as it was keeps its stamp. `TestLiveSpatial` measures it, off against on.
  **The model follows a wrong position**, so `ParseTracker` guards two misfires in Go: a
  `left` needs a sentence of the new lines that names the person (or is their own line) with
  an exit cue (`exitCues`), since small models list whoever the talk moved away from; and
  `dropStalePositions` strips the clauses naming someone who moved away ("behind the bar,
  beside Aria" keeps "behind the bar"), also when the delta copies the old position back.
- **Somebody next door has not arrived** (`TrackerInput.NextDoor`): with rooms as places, a person
  can be seen through a doorway. The prompt says where the absent in the same outermost place are
  (`nextDoor`: the nearest four at most, within two minutes, or a city's whole cast would be in earshot),
  and a position given to one of them does not bring them in when the new lines name their room.
  `TestLiveNextDoor` checks seen, heard and walking in (9 of 9 on Gemma 4 26B). Other worlds'
  prompts are unchanged.
- **Spots are the named parts of a place, and they give memory earshot** (phase 2;
  `locations.spots`, `character_state.spot`, `messages.spots`). With positions on and a place
  on the scene, the pass writes a `spot` per person before the position phrase; `spotOf` maps
  it to the place's own spelling (`SpotKey`) or adds it as new (at most `MaxNewSpots` a pass,
  `MaxSpots` in all; never another place on the map, `TrackerInput.OtherPlaces`). A spot shares the position's stamp (`positionHolds`), so it hides with
  it, and a new stamp starts from what still holds. `applySpots` adds new spots to the place
  and records on the message the pass read where everyone stood (names, JSON); both are in
  the snapshot and undone with the pass. The prompt gets "Parts of this place" in the location
  block and `spot · phrase` in the positions. Extraction reads those records over its window
  (`SpotsFrom`, `whereWas`); when people were apart, it is told who was where and that quiet
  words did not carry; each event then also gives `quiet` and `at` (a grammar enum of the window's spots), and Go sets a quiet event's witnesses to whoever was in that part (the model never narrows them itself). `ParseExtract` also does not re-add a named person who was in another
  part of the place from every listed witness. Hand edits: the Trackers panel's spot field and
  the Map panel's "Parts of this place" (`MapService.SetSpots`).
- **Ways on say which way they lie, and the absent cast is named, never located** (phase 3).
  `exitsOf` gives each exit `world.Compass` from the map coordinates as the user sees them
  ("Market (north, 10 minutes)"; too close to tell gives none). The story state block adds
  "Not here: …" with `NotHereNote` (`notHere`: cast who have been in a scene, latest first, then
  those with a tracked relation, at most `MaxNotHere`). It never says where they are: the
  meanwhile pass's moves must not leak into the scene.
