# The world: lore, the map, travel, the clock, openings, scenes and searching them

Design rules moved out of the root `CLAUDE.md`, which keeps one line for each and
points here. `<config>` is the app's config folder (`%APPDATA%\ipg` on Windows,
`~/.config/ipg` on Linux). Plans under `~/.claude/plans/` live on the Windows machine only.

- **Lore activates per book, and one query embedding serves the whole turn.** Each enabled book
  scans its own `scan_depth` latest messages (`lore.Activate`: SillyTavern keys, secondary
  logic, Unicode whole words, `/regex/flags` keys, constants first then highest order within
  the book's budget, written in ascending order to the before/after world-info markers).
  Semantic entries also activate at cosine >= the book's threshold (default 0.55, measured on
  Qwen3-Embedding). `ChatService.lazyEmbed` embeds the turn's query once, on first use, for
  both lore and memory recall. ST positions other than before/after the card are placed after,
  probability and recursion are not done; imports say so.
- **The map grows from lore as the story reaches its places.** A place pass (`readPlaces`,
  batches of `prompt.PlacesBatch`, background or "Read places now") records per lore entry
  whether it is a single travelable place (kingdoms and regions are not), its map name, its
  neighbours with minutes, and a compass direction; editing an entry's content resets it.
  After each reply `growMap` (no model call) scans the latest `growScan` story messages with
  `placeKeys` only (the place name and the keys containing it, so a race entry keyed with its
  village does not grow the village on every mention of the race), creates the location from
  the entry (`lore_entry_id`, `origin_msg`), places it with `world.Place`, and joins it to
  neighbours on the map (the shorter time when two entries disagree). `retrack` removes places
  a changed message brought (`ungrow`), unless someone is there; a place the user deletes is
  marked `removed` and never grows back. A place already drawn by hand under one of its names
  is linked instead. "Read places now" (`LoreService.ReadPlaces`) reads, then draws every known
  place at once (`drawPlaces`: no `origin_msg`, so nothing ungrows them; clusters grow from
  what is drawn, a near name resolves through the other entries' keys). `ParsePlaces` drops a
  place whose name is not in the entry's own title or keys. It also keeps which place one is
  `inside` (`lore_entries.place_inside`), only when the entry itself names it: the place is then
  drawn on that one's map, its container first when only the lore knows it, with a way in unless
  something in there already leads to it. A container the user took off is passed over for what
  held it. `ungrow` takes both off, but nothing that holds somebody or another place. "Read
  again" (`ReadPlacesAgain`) rereads entries read before 0.5; it moves nothing already drawn, and
  an entry keeps its old reading until the new one is in. Two inns may each have a "Common Room":
  a place inside something is an entry's only when the lore puts it there, and the name alone
  draws none of them unless its holder is named too or the scene is in there. The current place's own lore entry is skipped in `loreBlocks`, since its
  text is already the location description. Growth never writes to the transcript: it reports
  `map.updated` and the chat shows a passing note. The map is not bounded to the default
  1000×640 canvas: `world.Place` stays within the canvas widened to every existing place,
  and "Tidy layout" (`MapService.Tidy`, `world.Layout`: springs sized by journey time,
  label-aware repulsion, then an overlap-removal pass) may spread it further; it returns the
  old positions and `MoveLocations` undoes it.
- **Lorebook people are offered as cast, never made automatically** (`app/lorepeople.go`,
  `prompt/people.go`, `store/lorepeople.go`; plan `~/.claude/plans/lore-characters.md`).
  A people pass (`KindPeople`, after the place pass, under the same "grow from lore" switch,
  `peopleBatchesPerRun`; a lorebook import schedules the background run) reads each entry once
  that is not a place (`lore_entries.person`: '' unread, yes, no, `dismissed`; editing the content
  resets it unless dismissed). Only someone who could walk into a scene counts, by the user's
  decision: no gods, dead, legends, peoples, factions or kinds of creature. `ParsePeople` keeps a
  name only from the entry's own title or keys (`namedBy`), that reads as a name (not a role, a
  group or a possessive "Einhasad's temple"). An entry naming somebody already in the cast is
  linked to them (`characters.lore_entry_id`) and never offered. The rest are `lore` ideas
  first in `CharacterService.Ideas`; `DraftFromLore` fleshes the entry out with the Conceive call
  (`ExistingCard` = the entry, the entry itself left out of the call's lore via `skipLore`,
  placed where the entry says when that is on the map, `lorePlace`), the user reviews it, and
  `AdoptFromLore` stores and links it; `DismissLorePerson` stops the offer. **Any entry can be
  made a character by hand** (the Lore screen's "Make a character", for people the pass missed):
  `lorePerson` reads any entry (named by its title, else its first key), refuses one a character
  holds (`LoreService.LoreHolders`, shown as "→ name"), and adopting marks it a person so its
  other entries go by that name. `LoreCharacter.svelte` is the draft-review-adopt panel for both
  screens.
  **A turn brings lore people into the cast when the story reaches them, by the user's wish**
  (`app/lorecast.go`, under the same switch). In `Send`, after the player's line and before the
  speaker pick, `castFromLore` takes the person entries nobody holds that the turn's activation
  brings in by a key (not constant, not meaning) and whose name is in the latest `growScan`
  messages (a card site keyed Monica as "Oh"), up to `maxLoreArrivals` (3) a turn; each is
  fleshed out (`draftLore`) and stored (`adoptLore`) with no review, then `cast.joined` gives the
  chat a passing note. A failed card is skipped (it comes on a later turn); Stop ends the turn.
  Mentioned is not here: they start where the entry says, and join the scene only if that is the
  scene's place. Deleting a character linked to a lore entry dismisses it
  (`store.DeleteCharacter`), so the next mention does not bring them back. Measured
  (`TestLiveLoreCast`): a turn naming two lore people and a goddess took 1m38s (two cards, two
  appearances, the reply); both joined, the one living at the tavern in the scene, and the reply
  used them. **Openings run it too, on their text** (`castFromLore`'s `seed`): `Begin` on the
  wish, before the setup call, then `bringLoreIn` puts whoever it named in the opening;
  `NewScene` on the title, pitch and newcomer names, before `growScene` (so a wish reads them as
  cast and a newcomer by their name is them), and they join through `choice.With`; narrating an
  arrival on the journey's pitch. **"Read the lorebooks now"** (`LoreService.ReadAll`, the Lore
  tab) reads every unread entry, places then people, reporting `lore.reading` (phase, left); it
  creates and draws nothing. An unreadable people answer reads its batch as nobody (as memory
  saves an empty window); places get two retries. `ReadStatus` says what is left and how many
  people are found but not cast. **The entry stays
  and is linked**: `sceneLoreSkip` leaves it out of `loreBlocks` while the character is present
  (their card says it), and it activates as before while they are away; so does any other entry
  the pass found about somebody of their name (books describe a person twice; `lorePeople`
  offers each name once). `ParsePeople` also refuses several people as one ("Grassy, Woody,
  Bricky", `several`). `TestLiveLorePeople` scores a known book and, with `IPG_LORE`, lists
  what a real World Info book gives: on a 399-entry book, ~80 of 104 right before the prompt
  named past-era legends and combat foes; on its misreads after, 33 of 35 (named robots and
  living villains count, by the prompt).
- **A suggested place that may be another name for one is asked about, never joined.** Small
  models rename places ("the Old Mill", "Abandoned Mill"). `notePlaces` leaves out a name whose
  `prompt.PlaceKey` (no article, accents or punctuation) is on the map or was ever suggested,
  dismissed ones included. `prompt.MatchPlace` finds the close ones for `MemoryView.SamePlaces`
  (the map first, then earlier suggestions): the same words without the describing ones, one
  letter apart, or up to two words more, with one word per kind of place (inn, tavern, posada).
  A word for a part, a building or a counterpart ("cellar", "docks", "new", "north") or a
  number keeps two places apart. "Same place" dismisses the suggestion; the other is untouched.
- **A place may hold places** (`locations.parent_id`, NULL for the world's own map; `world.Tree`,
  `store/nested.go`). A room is a place like any other, and x/y are on the map of whatever holds
  it. Being in a city is not being in its tavern: presence is exact. The way in is an ordinary
  `connections` row, so a deep room without one is reached only through its neighbours, and
  journeys need no rule of their own. Ways may cross levels; each map draws them between what it
  shows (`mapview.ts`). Deleting a place moves what it held up a level. Each place may have its
  own map picture; places are read from a picture on the world's map only. A spot stays a part of
  one room, with no scene of its own.
- **A model only reads and writes labelled place names** (`app/placelabels.go`). A name two
  places share becomes "Kitchen (Apartment)", with as many holders as it takes; `findPlace` reads
  one back. Never store a labelled name, and never look a place up by its plain lowercase name.
  Prompts list at most `maxListedPlaces` places and `maxExits` ways, the nearest first
  (`listedPlaces` keeps any a thread or wish names): a map with rooms outgrows a 16k context.
- **Places can be made from an idea; nothing is stored until it is added** (`app/makeplaces.go`,
  `prompt/makeplaces.go`, `InventPlaces.svelte`): one place, a place with rooms, or the inside of
  one there is. One call sees the world, the lore the idea activates and the holding place, never
  the story. The model says which earlier rooms each is reached from; Go drops repeats, gives a
  room that names none the one before it, joins the neighbours of an unticked room, lets only the
  first lead out and draws the map, so every room can be reached. Rooms added to a map with places
  go beside them. Inhabitants are in the text only: no cast is made. The undo is the map import's
  record, so it takes back the last batch of either kind, and keeps a place somebody is in. Asked
  only to "branch", Gemma 4 26B wrote 13 rooms in one line; `forks` states how many forks and dead
  ends (3 forks in 14 rooms). Asked for rooms alone it gave an apartment a gallery and a terrace and
  no kitchen or bathroom, so the answer first lists what such a place cannot do without (`needs`),
  and each room says its plain `kind` before its name (5 of 5 small apartments then had all four
  rooms). It would not stop writing "The Culinary Gallery", so in an `everyday` place Go names a room
  by its kind (`everydayName`), unless two share it or the idea gave the name: "I go to the kitchen"
  must find it. `TestLiveOrdinaryRooms` checks both. `TestLiveInventPlaces` (`IPG_INVENT` picks cases).
- **Room to room is a move like any other, only quieter.** Within one outermost place the line
  says "went to", there is no title card (`SceneStarted.Within`) and the off-screen update waits
  (`memory.md`).
- **A nearby place named in a message is offered, never entered** (`moveoffer.ts`,
  `MoveOffer.svelte`): no model call, whole words, the longest name over one inside it, then the
  last named. Everyone present is ticked to come.
- **Where a message goes is asked when it is sent, never while it is written** (`Chat.svelte`,
  `send`): an offer shown while typing, once taken, sent half a sentence. Only words that go there
  ask (`Offer.goes`); a nearby place merely named is offered after sending, or every mention of a
  room would hold a message up. Enter goes, but not one held down. Going,
  `SendAndTravel` stores the line in the old room, with no reply, and moves in one transaction, so a failure stores nothing.
- **A place further off, or not on the map, is offered only when the words go there** (`going.ts`,
  `offerFor`): "I went directly to the Train Station" named a place no map had, and nothing was
  offered. No model call: a verb of going, a preposition and a name, in English and Spanish. It
  errs towards silence: speech, wishes, memories, other people's moves, furniture, people and
  things moved ("I move my hand to the lamp") do not count, nor the scene's own place. Somebody with no card is told from a place three ways
  (`isSomebody`, `ChatView.Mentioned`), as "I go towards Harlan" offered to add Harlan: memory has
  noted them, the open scene speaks of them as a person ("Harlan nods"), or the message does ("in
  front of him"). A name that says its kind ("Harlan Hotel", `KIND` in `going.ts`) is a place all
  the same. The spots of the place they are in do not silence an offer: the tracker makes "train
  station" a spot of the street from the very line that goes there. "The station" finds the Train
  Station before anything is added. A new place is `GoToNewPlace`: made, joined to where the player is (or to
  what holds it on that map) and gone to, with the line, in one transaction. The user may rename it
  and choose its map (`ChatView.NewPlaceOn`); from an indoor room it starts outside unless it is
  named as a room (`levelFor`). **Every wording fix brings a line in `moveoffer.test.ts`.**
- **A place is described from what was told there** (`prompt/describeplace.go`,
  `app/describeplace.go`). `DescribePlace` suggests a description, indoors and spots to the Map
  panel, which offers them as it does a backdrop's reading; nothing is stored. It reads the first
  messages told at the place (an arrival) and the latest (`LocationStory`), the user's wish, the
  holder and the lore. A description outlives the moment, so the prompt leaves out weather, hour
  and deeds, and Go drops any sentence naming one of the cast, unless the place's name, its
  description or the wish has them. **Only a place made by `GoToNewPlace` is described unasked**
  (`places.undescribed.<world>`): in the background, once, while its description is blank, and
  not before the player writes on or leaves, since until then the arrival may be regenerated.
  `TestLiveDescribePlace` checks the wording.
- **Travel ends the scene.** `ChatService.Travel` closes every presence, opens a scene at the
  destination, moves the player and chosen companions, brings in whoever lives there, advances
  the clock by the shortest path (`world.Distance`; unreachable costs no time) and writes a
  `system` line. Travelling from a scene with no location only sets its location. **History
  spans scenes** (`loadWindow`), so a journey never wipes context; ghosting thins it, and with
  `FreshScenes` on earlier scenes leave once memory covers them.
  No card greeting is posted on arriving. "Narrate the arrival" sends the narrator an empty
  turn; while the scene holds only the journey line, `reply` makes it a scene opening
  (`arrivalOf`, the pitch Travel keeps under `scene.pitch.<world>`, `genSceneOpening`), since a
  plain reply over a history ending at the old place kept describing the old place, and
  regenerating it reuses the pitch (`sceneOpeningOf`).
- **The clock is app state.** `worlds.clock` is minutes since 00:00 on day 1 (new worlds start
  at 08:00), with an optional `calendar_start` date. `world.At` breaks it down; the frontend
  only formats. Every message records the clock it was written at (`messages.clock`, -1 when
  older than the clock). The prompt gets it through the `trackers` marker ("[Story state]":
  time, place, who is here) and the location marker carries the description and the ways on.
  Setting an absolute time records the next story index in `worlds.clock_set_from`
  (migration 035). A tracker working through older lines uses their recorded
  time, omits the current calendar and cannot charge minutes. Undo skips the
  old minutes too. Setting the time is allowed during a tracker call, so the
  pass checks again within its write transaction. Relative jumps and travel
  add to the clock and preserve this boundary. As before, jumps below zero
  stop at day one. Older worlds and archives have no record of prior manual
  time settings and start at a boundary of zero.
- **Example worlds ship as specs, built on request** (`app/examples.go`,
  `internal/app/examples/<id>.json`, optional portraits in `examples/<id>/`). Not exported
  archives: a spec stays easy to edit and cannot drift with the schema. `WorldService.Examples`
  lists them and `AddExample` builds one as a new world with the store calls a tidied import
  makes: cards in the tidied shape (labels in English, "Look:" included), outfit and inventory
  as tracked state, the past as `origin = card` events only they hold, places with spots and
  ways, one lorebook, an unheard rumour, the start hour, and an opening wish under
  `opening.hint.<world>`, which `ChatView.OpeningHint` offers in the Begin panel until the
  story begins. The player is left to the user: **while the player still has the default name
  "You" (`ChatView.PlayerUnnamed`), the Begin panel asks for a name (required) and a line
  about them** (`CharacterService.NamePlayer`, which changes nothing else of the card), since
  every prompt names the player and "Write its opening for You" turned the story into second
  person and memory into "You llegó". A missing portrait file is skipped. **An opening wish calls
  the player "my character"**, and `OpeningNudge` says who that is: with "someone new has just
  walked in" the narrator gave the part to an invented stranger (4 of 4 openings, 0 of 8 after),
  and "I" once pulled the story into second person.
  **Valdoria ships in Spanish and English** (`valdoria`, `valdoria-en`): one world, its pictures
  shared through `pictures`, and `TestValdoriaIsTheSameInBothLanguages` fails when only one of
  them changes shape.
  A lore entry the place pass would take for a place the spec already draws under
  another name is marked `notAPlace` (read as no place): "Durnhal y los enanos" grew a "Durnhal"
  beside "Ruinas de Durnhal", and linking it to the place would hide it while the scene is there.
  `TestExamplesBuild` checks every spec; `TestLiveExampleWorld` plays the Spanish one.
- **A story opens with "Begin the story", never with a card greeting** (`ChatService.Begin`,
  `app/opening.go`, `prompt.OpeningNudge`). **Place and company are app state, decided before
  the narrator writes**: one grammar-constrained setup call (`prompt.BuildSetup`/`ParseSetup`)
  picks a map place (only when the scene has none) and up to `MaxSetupWith` of the cast;
  `setUpOpening` applies it with `locateScene` (shared with Travel from nowhere) and
  `joinScene`. An unusable answer falls back to where a chosen, or any, placed character is;
  a server that is not there or refuses the key fails the opening before anything is placed.
  Never leave this to the tracker pass: a small model reliably misses arrivals in an opening.
  The narrator then writes the first message through the normal pipeline (`genOpening`: no
  history, no roll) for the cast now present. With no history to scan, lore activation and
  memory recall look up `openingSeed` (world, place, player, present cores, the user's
  optional hint). The hint is kept
  under `opening.hint.<world>` so regenerating the opening (`isOpening`) keeps it, and the
  preview of an empty world with nobody addressed shows the opening. Cards still import
  `first_mes` and alternate greetings, but nothing uses them and the editor hides them. (There
  is no card export: a character leaves the app only inside a world archive.)
- **A scene can end without travel** (`app/newscene.go`, `prompt/scenes.go`, `NewScene.svelte`
  behind the scene bar's "End scene"). `SuggestScenes` makes one grammar-constrained call for
  one card per brief. **Go decides what each card is about; the model only dramatises it**
  (`app/scenehooks.go`, plan `~/.claude/plans/scene-hooks.md`): left to its own
  ideas a small model wrote tableaux ("a priest alone at the altar watching incense smoke";
  `TestLiveSceneHooks`' judge scored 1.8 of 5 for specific and appealing, about 3.4 with hooks).
  The first brief is `follow` (with this scene's threads); the others are hooks
  (`sceneHookCands`: stalest open thread, the unheard rumour, a want, a bond toward the player,
  a miss rolled this scene with what came of it, an uncarded person the story keeps mentioning,
  someone away or never met), picked by score, of different kinds and people
  (`pickHooks`), each with only facts the player may know (`arcLook` with the player as viewer;
  summaries for "the story so far"; cast notes of mood and regard). The screen sends the keys
  of hooks already shown (`SceneRequest.Avoid`) so "New ideas" walks the story's material, and
  `Only` rerolls one card. **Each card also has a shape, the kind of scene, chosen in Go apart
  from its hook** (`app/scenevariety.go`, plan `~/.claude/plans/scene-variety.md`):
  the user found every card a confrontation, since every brief and the craft rules asked for
  pressure. `prompt.SceneShapes` (cozy, romance, comedy, festivity, discovery, mystery, drama,
  action) each carry an ask (`shapeAsk`, "Shape: …" under the brief); `assignShapes` gives
  each hook a shape its kind fits (`shapeFits`: a miss is never cozy), unlike the panel's other
  cards (`SceneRequest.Shapes` on a reroll) and the shapes recent scene ends showed; follow
  has none. A mood chip (`SceneRequest.Mood`) gives every card, follow included, one shape and
  favours the hooks it fits. What full suggestions showed is recorded per scene end under
  `scene.shown.<world>`, and a hook shown at a recent earlier end loses score (`freshen`, with
  a little random jitter, so the hook order is partly chance); places no scene has been set at
  are hooks too (`HookPlace`). The craft rules ask for "a reason to care" and a last beat the
  player wants to answer (an invitation as well as a threat). With too few hooks, the old fixed directions
  (`prompt.SceneDirections`, fixed because a small model asked for three ideas writes one three
  times) fill in, and old captures (no `Briefs`) parse as before. The prompt is craft first
  (mid-action, one concrete detail, a stake, the last sentence a beat the player must answer,
  only follow may stay where and when the scene ended). Each card is an emoji,
  title and pitch, its `Hook`, **plus app state**: a map place (here first), hours passed
  (capped at `MaxSceneHours`) and up to `MaxSceneWith` of the cast, and, only when the wish asks
  or the story needs it, a `newPlace` (name, about, the listed place it is near, minutes) and up
  to `MaxCardNewcomers` newcomers (name, idea; people the story mentions with no card,
  `SceneCardsInput.Mentioned`, keep their names). It changes nothing; the screen can drop a
  card's new place or newcomer and toggle who of the cast comes. **"Just begin" with a wish reads it** (`ReadWish`: one
  `BuildSceneWish`/`ParseSceneWish` call, capture purpose `scenewish`, into place, new place,
  and `MaxWishNewcomers` newcomers; the player's chosen time stays, **and so does the company
  they pick on the panel** (present cast pre-ticked), plus anyone of the cast the wish names
  (`wishCompany`, by Go, whatever the model's `with` says: it dropped named people);
  the model copies `where` from the wish in its own words and **Go decides whether it is on the
  map** (`resolveWhere`: a full or shortened listed name is that place, anything else is new),
  because asked to pick a listed place before saying whether one is new, a small model picks
  here and writes null); both scene calls see the map's ways with compass directions
  (`SceneWay`), and a new place carries a `dir` that `world.Place` leans towards;
  an unusable reading, or no wish, keeps here with everyone present. Before the scene starts,
  `growScene` (`app/scenegrowth.go`) draws a new place beside the one it is near
  (`addScenePlace`: an existing place or lore entry by that name is used instead; no
  `origin_msg`, so nothing ungrows it; `map.updated`; one `inside` a listed place goes on that
  place's map, and one `leavesTheMap` minutes from a room is out in the world), and invents each newcomer with the
  Conceive call (`conceiveIn`, idea plus pitch plus what the player witnessed of them) and
  stores them (`storeConceived`) so they join; their appearance is drafted after the opening.
  The narrator never moves the scene or brings people: that is all app state.
  `NewScene` applies a card or the player's own wish like Travel: `StartScene`, the clock (hours plus any journey), the player,
  the named cast join, the unnamed present leave (offstage when the scene stays, behind when it
  moves), residents of a new place meet them; a `system` line ("A new scene begins: …") marks
  it, then the narrator writes the opening over the history (`genSceneOpening`,
  `prompt.SceneNudge`). The pitch is kept under `scene.pitch.<world>` with the scene id, so
  regenerating that opening (`sceneOpeningOf`) reuses it. The background run after it
  remembers the ended scene and runs meanwhile, as after travel.
- **The chat screen shows the open scene only; the prompt does not** (M14; `app/scenetrail.go`,
  `store/scenetrail.go`, `SceneTrail.svelte`). `ChatView.Messages`/`HasOlder` are the open
  scene's (`LatestSceneMessages`), `Started` says the world has any message (the Begin panel
  depends on it, not on an empty scene) and `Previous` is the scene before, with its summary
  or its last `previousTail` story lines, for the "Previously" card. `ChatService.Scenes`
  lists scenes with messages (`N`, title, place, start clock, summary and `SummaryState`:
  open, ready, pending, short, skipped), and `Older(world, scene, …)` pages one scene ("" is
  the open one) for the live transcript and the read-only reader alike. **This is
  presentation only**: a turn's history still spans scenes (`loadWindow`) unless
  `FreshScenes` is on (see memory). `scenes.title` keeps the
  title card's title (`announceScene`). The reader shows no tools, hides the composer and
  stage, and blocks every shortcut but Esc, so nothing acts on the live scene unseen.
- **A new scene gets a title card, which the prompts never see** (`app/titlecard.go`,
  `TitleCard.svelte`). The opening (`Begin`), `Travel` and `NewScene` emit `scene.started`
  (`SceneStarted`: kind, the card's title, place, minutes passed, clock) as soon as the scene
  is set up, before the narrator writes; the chat shows the card over the stage (on a strip of
  its own while the stage is hidden or empty) for a few seconds and reloads the view at once,
  so the new place and company are up while the opening streams. Nothing is stored for it.
- **Go decides what a wish's place is a part of when the words say so** (`partOf`): "the Gilded
  Eel's cellar" is a Cellar inside the Gilded Eel even if the model left `inside` empty, which
  Gemma 4 26B did; "north of Giran" and "the road out of Giran" are beside it, and "Dion's Rest" is a
  name of its own unless the model says it is inside. `TestLivePlacesInside` checks the lore and the
  wish (7 of 7 lore places right on that model).
  These word lists are in English and Spanish, because the model answers in the story's language:
  "aquí" is here, "en el Ancla" the listed inn, "el mercado de Dion" a Mercado inside Dion.
  `TestLiveWishInSpanish` checks it.
- **Searching the story reads the whole transcript, and only when asked** (`app/search.go`,
  `store.SearchMessages`): a row at a time, newest first, up to `searchLimit` lines holding every
  word. `fold` keeps one rune for one rune, so a match's place in the folded text is its place in
  the line. The screen goes to a line by paging back to it (`Chat.goTo`), in the reader for a past
  scene. The story as text is written by the screen (`storytext.ts`), since its headings are in
  the interface's language; Go only saves the file.
