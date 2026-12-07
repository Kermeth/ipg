# Characters: import tidy, groups, bonds, colours, invention and roles

Design rules moved out of the root `CLAUDE.md`, which keeps one line for each and
points here. `<config>` is the app's config folder (`%APPDATA%\ipg` on Windows,
`~/.config/ipg` on Linux). Plans under `~/.claude/plans/` live on the Windows machine only.

- **An imported card is tidied by one model call** (`ChatService.TidyCard`, `prompt.BuildTidy`
  / `ParseTidy`, `app/tidy.go`), which the Cast screen calls after each `Import`. The
  description becomes labelled paragraphs (Who/Look/Tells/Wants/Intimacy) with **no length
  cap**, by the user's wish; a core, personality, roll tags and example lines (only when the
  card has none) fill their fields; outfit and inventory seed `character_state` when nothing
  tracks it yet; told episodes of the past become `origin = card` events (undated: stored at clock 0, they
  read "Day 1, night" in recall until `eventWhen` dropped their time) witnessed by the
  character alone; what the card says about the world (its scenario above all) becomes up to
  `MaxTidyLore` entries in a lorebook of its own, "From <name>'s card", and the scenario field
  is emptied. The replaced text is kept in `characters.original` (JSON, with the book's id) and
  `CharacterService.RestoreCard` puts it back and deletes the card's events and book (state
  stays). Deleting a character (`store.DeleteCharacter`) deletes the events they were the last
  witness of (nobody could recall them), keeps shared ones, and, when asked
  (`CharacterService.Delete(id, withLore)`; `CardLore` names the book for the confirmation),
  deletes the card's book. A failed or skipped tidy leaves the card as imported. **A card's scenario never
  reaches a prompt** (`toPromptChar` leaves it out, and the editor hides it): it is a card
  author's world, which the world description and lore replace, and it would only ever reach
  the model on that character's turns. The derived core (`firstSentence` via
  `proseFrom`) skips headings, rules, `a | b` tag rows and quoted lines.
- **A card of several characters becomes one character each** (`tidyGroup`, `prompt/split.go`).
  Before the tidy, one short call (`BuildSplit`/`ParseSplit`) classifies every named person as
  `plays` yes or no (in the story's scenes, or only backstory); explicit classification, not
  omission, is what keeps a card's past betrayers out. A card titled with one person's name
  alone (no "&"/"and"/",") is that person's card whatever the answer says. With two or more,
  the imported character takes the first name and the others are created with the card's
  text and portrait (someone already in the world is not made again); each gets a focused
  tidy (`TidyInput.Focus/Others`) with bonds to the rest, and only the first takes the world
  lore. A failed member keeps the card's text and is reported in `CardTidy.Untidied`. Any
  failure of the split call itself means a card of one. `TestLiveSplit` measures it.
- **Bonds are relationships a card sets up before the story, and the user wants them**
  (siblings, old friends, the player's maid; `characters.bonds`, `store.Bond`,
  `prompt/bonds.go`). Each is `{with, bond, closeness}`, where `with` is a name (matched by
  `prompt.SameName`, so the other card may come later) or `{{user}}`. The tidy extracts up to
  `MaxTidyBonds` and drops a card site's " - subtitle" from the name (`prompt.CardName`; both
  undone by `RestoreCard`); a bond toward the player seeds `character_state.closeness` (x2)
  when nothing tracks it yet. The speaker's card block lists all their bonds; the present
  cast shows only bonds between people who are here. Bonds are card data, never tracker
  state: the tracker's `relation` is toward the player only, and `ParseTracker` drops one
  that names someone else. Memory blocks are macro-expanded, since card events keep `{{user}}`.
- **Each character has a colour, hex only, and the prompts never see it** (`characters.colour`,
  `CharacterService.SetColour`, `frontend/src/lib/colour.ts`, `colours.svelte.ts`). The user
  may pick one; empty, the screen takes the most vivid hue of the portrait (`vividHue`, sampled
  once per portrait version on a canvas), else a hue from the name. Characters whose portraits
  are the same image (a split card's members) are spread evenly round the wheel from its hue
  in name order (`spreadHue`), so they never share a colour. Every colour is pulled
  into a lightness band that reads on the dark ground (`readable`) and shown on names (the
  transcript, the rail, Cast, the stage, where the speaker also stands in a pool of it) and on
  speech: a character's own quotes, and a narrator's quotes placed by `voices.ts` (a guess: a speech tag first, a nameless one such as "the dockworker bellows" leaving it uncoloured, then
  the first name of the nearest sentence before it in its paragraph, else a speech tag after
  it, else the last person named; the player is never a candidate). It
  reaches style attributes, so like palette colours it is `theme.NormalizeColor` on the way in
  and again on the way out of storage (an archive could carry anything).
- **A character can be invented from an idea; nothing is stored until it is adopted**
  (`app/conceive.go`, `prompt/conceive.go`, `NewCharacter.svelte`, `ConceivedReview.svelte`).
  `ChatService.Conceive` makes one call whose answer has the import tidy's shape plus a name
  and **no lore** (inventing somebody never writes world facts); the idea, an optional name,
  rolled traits, a map place and a bond go in, with the lore the idea activates
  (`loreBlocks` over a one-message seed, capped at `conceiveLoreRunes`) and the cast's cores.
  `ParseConceive` reuses `ParseTidy` (through `decodeObject`), drops a name already the cast's
  or the player's (the wished name wins when free), caps bonds at `MaxConceiveBonds` and strips
  an "(Importance: n)" copied into the past. `AdoptCharacter` writes the card with the tidy's
  own helpers (`seedCardState`, `addBackstory`), places them (`placeNew`: the scene's place
  joins them only with `bringIn`, since presence and position move together), then
  `seedAppearance`. No `original` is kept, so `RestoreCard` does not apply.
  **A thin card is fleshed out by the same call** (`app/fleshout.go`, the editor's "Flesh out"):
  `ConceiveInput.Existing` carries the card as facts to keep (the character is left out of the
  cast so their own name is free), with the user's optional hint as the way to take them
  further. Small models move a thin card's facts into the examples or the past, so
  `ParseConceive` carries any sentence of the old description or personality whose words the
  new description, personality and core no longer cover (`LostFacts`) into an "Also:" line.
  `ApplyFleshOut` keeps the replaced text as `original` (an import's original, if kept, stays
  the one), merges bonds (`mergeBonds`: theirs stay), seeds state only where empty and adds
  the past as card events, so `RestoreCard` undoes it all. **The player's own card can be
  fleshed out too** (`ExistingCard.Player`): the model describes them and never decides for
  them; their card is the description alone, so the personality is folded into it as a
  "Personality:" line, and core, examples and bonds with themselves are dropped. The review
  hides those fields and the interview for the player.
  **Ingredients are rolled in Go** (`internal/inspire`, `CharacterService.RollTraits`): six
  tables by row index; the screen shows `inspire.<table>.<row>` from the catalogs, the prompt
  reads Go's English (`Trait.Prompt`), and `inspire.Resolve` turns the screen's rows back
  into text, so the prompt never reads text the screen sent. Append rows, never reorder;
  `TestCatalogsCoverInspirationRows` checks every row has its English key. **Rows fit
  settings** (`Row.In`: fantasy, modern, scifi; empty fits any world): a world rolls for its
  setting (`InspireSetting`, kept under `inspire.setting.<world>`; until the user picks one,
  `inspire.Guess` reads it from the world's name and description by cue words, else "" for
  rows that fit any world). A locked row stays whatever the setting.
  **Sparks** (`SuggestCharacters`, `prompt/sparks.go`) are one call for three people in fixed
  directions (`SparkDirections`: belongs, bond, trouble), each with a place and a `with` as
  grammar enums (empty places listed first); it works before the story begins. It reads the
  lore two ways: the user's wish and traits activate entries as a turn does, sent whole (capped
  at `MaxSparkLoreText`), and every other entry of an enabled book goes by title and the gist
  of its first sentence (`LoreGist`), capped tightly (`maxSparkLore` entries, `maxSparkGist`
  each, `maxSparkGistTotal` in all, then titles alone) since it rides on every press.
  **Rework** (`app/refine.go`, `prompt/rework.go`) rewrites description, personality, core or
  examples by instruction, for a draft or a saved card (the editor marks it unsaved).
  **Interview** talks with the card as the screen holds it through the active preset with
  nothing of the story (no memory, trackers, positions, lore, place or rolls) and a short-answer
  nudge, streaming as `interview.stream`, never `chat.stream`; nothing is stored, and an
  answer can be kept as example dialogue. Capture purposes: `conceive`, `sparks`, `rework`.
  **People the story keeps mentioning** are counted (`app/roles.go`, plan
  `~/.claude/plans/named-roles.md`): extraction's `notePeople` bumps
  `memory_suggestions.mentions` once per window, and records the scene in
  `suggestion_scenes`, for each uncarded person among its new people (suggested on first
  sight) and its events' characters (counted only once suggested). **Recurring is counted in
  scenes**: at `PromoteScenes` (2) it sets `nudged` and emits `cast.recurring`, which the chat
  shows once as a passing note opening `DraftCast`; three windows of one long scene never do.
  **Each new person has a kind** (`prompt.MentionKinds`: person, role, group, creature) and a
  role; `classifyMention` settles it in Go (a lowercase or role-named "person" is a role, a
  plural one a group, and `commonNoun` demotes "Innkeeper" when the window and the events only
  ever write "the innkeeper"). **Bands and creatures are suggested as lore, never as
  characters**: extraction lists them in a list of their own, `new_groups` (asked inside
  `new_people`, and even told to, the model never listed one; with its own slot it left it
  empty until a closing line of the user message asked), merged into `NewPeople` with kind
  `group`/`creature`; they are one suggestion per `prompt.LoreKey` (no article, either number),
  counted also when an event's text names them (`TextMentions`), never suggested once the
  lore has an entry by that title or key, and shown on the Memory screen from 2 scenes
  (`worthShowing`, which also hides role-only people below it). "Add to lore"
  (`MemoryService.AddSuggestedLore`) writes an entry (title, `LoreKeys` in both numbers, the
  note as content) into the book the screen names ("From the story"), made if missing.
  **A role-only person
  ("the innkeeper") is one suggestion per role and place** (no name; `location_id`), shown in
  Ideas and the scene hooks only from 2 scenes (`worthOffering`); a named mention with the
  same role at that place takes it over (`PersonMention.Takes`). **Measured on KoboldCpp
  (`TestLiveNamedRoles`): the model writes "the innkeeper" in an event's text but not in its
  characters**, and re-listed him as new with the role "runs the rusty anchor"; so extraction
  is shown the roles suggested here as "the innkeeper (no name yet)" (`ExtractInput.Unnamed`),
  a role-only suggestion also counts when an event's text speaks of it
  (`prompt.TextNamesRole`: the head word after an article, a Spanish contraction or a
  possessive), and a "role" that is a clause is dropped (`verbPhrase`). In Spanish
  (`TestLiveNamedRolesSpanish`) the model described the job in `new_people` ("dueño de el
  ancla oxidada") while every event said "el posadero", so `alignRoles` takes the events'
  word when it is the only unaccounted role. **Roles carry no English**: `RoleLabel` has no
  article, a role with its place is `prompt.RoleAt` ("posadero · El Ancla Oxidada"; `RoleHead`
  cuts at " · "), and the draft prompt writes the card in the story's language. Adopting one
  (`ChatService.DraftSuggested`/`AdoptSuggested`) has the model invent a name
  (`DraftInput.Role`, `ParseDraftFor` refuses the role or a taken name), stores the role with
  its place ("innkeeper · Rusty Anchor") and makes them a witness of the remembered chat
  events there that name the role (`rememberRole`; hand-edit-like, never undone). A scene
  card's newcomer that stands for a role is invented the same way (`roleNewcomer`).
  **`characters.role` is optional, empty by default, never the player's** (the editor hides it
  and `Update` clears it); a role holds at its place (`roleAt`: they are there, or the role
  names it), so "the innkeeper" there is them (`castByRole`, `whoIs`): extraction lists them as
  "Bram (the innkeeper)" (`KnownRoles`), notePeople never suggests the role again, recall puts
  the role in front of a query naming them (`withRoles`), `CoreOf` names the role, and
  "@innkeeper" addresses them (`people.ts`). `SameName` is unchanged. `DraftCharacter` also
  reads what the player witnessed of them from memory (`knownAbout`, shown to the model as
  "What the story has told of them before"). `CharacterService.Ideas` (no model call) lists
  those people, places nobody lives at and open threads naming nobody of the cast. **People
  are ranked by impact** (`impactOf`: the summed importance of the chat events about them, by
  name or, for a role, by role at their place), then scenes, then mentions, in Ideas, the
  scene hooks and the new scene's mentioned list. **An invented name starts with a letter Go
  rolls** (`nameInitial`, for drafts of a role and role newcomers): left alone the model named
  every innkeeper Bram.
