# Images and vision: expressions, the stage, image prompts, reading pictures and maps

Design rules moved out of the root `CLAUDE.md`, which keeps one line for each and
points here. `<config>` is the app's config folder (`%APPDATA%\ipg` on Windows,
`~/.config/ipg` on Linux). Plans under `~/.claude/plans/` live on the Windows machine only.

- **Faces follow the tracked mood; the prompts never see them** (`character_expressions`,
  `messages.mood`, `frontend/src/lib/expression.ts`). A character may have a portrait per
  expression label, SillyTavern's 28 or any name (`expressionLabel`: the file name's stem), stored
  by `PortraitService.SetExpression` through `portrait.NormalizeExpression`, which crops a tall
  sprite square from the top and keeps a transparent one a PNG. Each pass records on every
  message it read the speaker's mood after it (`applyMoods`, undone with the pass through
  `MsgMoods`), so an old message keeps the face it was said with. Matching a mood to a label is
  presentation only and lives in the frontend (`faceFor`: the mood's words in order, the label
  itself, then the expression the word means, then the nearest one the character has; a
  negated word is skipped; nothing matched is the main portrait). A tall sprite is cropped to
  its head (`topSquare`). Cards often only *link* their expression pack (Chub's
  `extensions.chub.expressions`): import keeps the links (`characters.expression_links`) and the
  Expressions panel downloads them only when asked, one `FetchExpression` per label, through
  `app/fetch.go`, which follows https only and refuses at connect time any address on this
  machine or its network (the model server is on localhost; `publicIP` also refuses CGNAT and
  tailnets, NAT64 and other special-use ranges), with a timeout and a size cap. **Every image
  from outside goes through `portrait.decode`**, which refuses a declared size past `MaxSide`
  or `MaxPixels` before decoding (decoders allocate from the header, so a tiny file can ask
  for gigabytes) and turns a decoder panic into an unreadable image.
  Images a card carries (V3 PNG chunks, `.charx`) are stored at import; a ZIP pack goes
  through `SetExpressionsFromZip`; `FromCard` reads a card file again (links and images) for
  a character imported before. **The stage** (`Stage.svelte`, above the transcript) draws the
  present cast standing, visual-novel style, so every expression also keeps its whole sprite
  (`sprite` column, `portrait.NormalizeSprite`: fit in 1024px, transparency kept) and a
  character their main picture uncropped (`characters.stage_image`, kept by `keepStageImage`
  before `SetPortrait` bumps the version). Images from before migration 020 have no sprite; the
  panel offers to download them again. **A place may have a backdrop** (`locations.backdrop`,
  `app/backdrop.go`: from a file or an https link through the same guarded fetch, scaled by
  `portrait.NormalizeBackdrop` to fit 1920px, always JPEG), drawn behind the stage while the
  scene is there (the stage shows even with nobody present when there is one); set in the
  Map's side panel. Every stored picture goes out through `imageDataURL`, which trusts the
  stored type only if it is one the app writes: an archive could carry any text there.
- **Image prompts are copied, never generated, and copying calls no model** (`internal/imgprompt`,
  `app/images.go`, `ImagePrompts.svelte`). The user makes images in
  InvokeAI on the same GPU once KoboldCpp is unloaded, so a prompt must be ready with no model
  server. The model writes one field per character, once: `characters.appearance`, the lasting
  look as tags (`prompt.BuildAppearance`/`ParseAppearance`, which drops clothing, expressions,
  framing, quality tags and the name), drafted by the import tidy when empty (`seedAppearance`,
  one more call; a failure costs only the appearance) or by "Draft" (`ChatService.DraftAppearance`).
  **The outfit in detail is a second image-only field** (`characters.outfit_tags`,
  `prompt.BuildOutfit`/`ParseOutfit`, capture purpose `outfit`), because the tracker's outfit is
  a short phrase on purpose (it rides in every story prompt). It records the tracked outfit it
  was written for (`outfit_from`); `CharacterPrompt` uses it only while the tracker still says
  that, else the tracked phrase, and reports `Stale` so the panel asks for a new draft
  (`ChatService.DraftOutfit`, or a hand edit through `ImageService.SaveOutfit`). The tidy seeds
  it with the appearance. Never feed it back into the tracker or the story.
  Everything else is `imgprompt.Build` in Go: the count tag, the appearance, the outfit, an
  expression's tags, and framing per kind (portrait, sprite, expressions, a place's
  backdrop lit for the clock). **Quality, safety, artist and style tags and the negative prompt
  are the user's, set in InvokeAI** (a style preset wraps the copied `{prompt}`), by the user's
  decision: the app writes no negative and has no image settings. Anima's conventions for the
  rest: count tag first, lowercase, spaces for underscores, **no weights** (Invoke's Compel and
  Anima's `(word:2)` differ). The expression set is one InvokeAI dynamic prompt
  (`{a|b|…}`, seed locked) or one line per label. Images come back through
  `PortraitService.AddExpressionImage`: the label from the file name if it is a known one, else
  from the prompt the tool wrote into the PNG (`cards.ImagePrompt`: `invokeai_metadata` or
  Forge's `parameters`, walked by hand under the card bounds) matched by `imgprompt.LabelOf`,
  which needs no expression's tag set inside another's (`TestExpressionSetsAreDistinct`); else
  the panel asks. The story prompts never see the appearance. The fake model in app tests
  answers appearance calls from `looks` and outfit calls from `outfits`, apart from `picks`.
- **A portrait is read only by a model that says it can see** (`app/portraitlook.go`,
  `prompt/portraitlook.go`). `llm.Info.Vision` comes from KoboldCpp's `/api/extra/version`
  (`"vision"`, true only with an mmproj loaded); any other server is asked through its
  `/v1/models` list, where OpenRouter declares each model's `architecture.input_modalities`
  (`"image"` means it sees; the configured model, or the only one listed). That answer is
  cached per client and model (`listedVision`; failures are not). Servers that say neither
  stay false, and images are never sent on a guess. `SettingsService.vision` asks the server afresh each
  time (`llm.Client.Vision`, never the probe cache: KoboldCpp may have restarted without its
  projector). `SettingsService.CanSee` gates the editor's "Read the
  portrait" button and the automatic reading after a portrait upload (skipped while the
  description has unsaved edits). `ChatService.ReadPortrait` sends the stage image (whole
  picture), else the portrait, as an `image_url` part (`llm.Message.Images`, marshalled as
  content parts only when present), and one call answers both looks: the description's
  "Look:" paragraph (`SpliceLook`: in place, else after "Who:", else at the end) and the
  appearance tags (`appearanceTags`, the same filter as `ParseAppearance`), merged with the
  current tags (kept unless the picture contradicts them). `ParsePortraitLook`
  drops sentences about the picture itself or what they wear. The old description is kept
  as `original` (`keepOriginal`), so `RestoreCard` undoes it. Captures (`portraitlook`) keep
  the messages without the image (`llm.WithoutImages`).
- **A map picture is read in sections, never whole, and only names and positions are trusted**
  (M15; `internal/mapread`, `prompt/mapread.go`, `app/mapimport.go`, `MapImport.svelte`).
  Measured on the user's map: the whole picture in one call comes back **invented** (made-up
  names in alphabetical order, repeated points); a section of `mapread.DefaultSide` (650) px
  reads right; links between places are guessed. So `MapImportService.ReadMap` cuts
  overlapping sections (`Tiles`), asks each for names and 0-1000 positions only
  (`BuildMapTile`; asking for links ran the answer out of tokens), rejects an answer that looks
  invented (`Suspicious`: three names on a point, or eight in alphabetical order) and reads it
  again in quarters, then `Merge` joins one label's readings (positions wander up to ~145 px
  between sections; a leading "The" is ignored; numbered series never merge; cut-short and
  cut-and-misread names merge **only when read near a cut side**, `cutNear`, or "Aden Castle"
  passes for a cut "Devastated Castle"; a spelling tie goes to words other places share) and
  flags doubts (`Edge`, `Single`, `Spelling`) for the review. Ways come from geometry
  (`Ways`: a relative neighbourhood graph, sparse like roads). **There is no sea check**: on
  the user's map no colour told sea from land, so the review marks ferries (twice the time).
  A read is kept in memory per world and picture hash, so Stop or a failed section resumes
  without re-reading; nothing is stored before `ApplyMapImport`, which links places already
  on the map and lore places (place name, title or key) by name, scales 1 map unit per picture
  pixel, and records itself for `UndoMapImport` (`MapView.ImportUndo`). Gated by
  `SettingsService.vision` like every vision feature. `prompt.TestLiveMapRead` reads a whole
  map (`IPG_MAP`, optional `IPG_MAP_TRUTH`) to tune the cut; no map picture or list of its
  names is committed. **The picture can stay under the map** (migration 029, `worlds.map_image`
  with the rectangle it covers; `MapService.SetMapBackground` puts one at one unit per pixel
  from the origin, where an import puts places); while it shows, the Map tab draws the
  review's look (small dots, outlined ways, names only where they matter). **Sea crossings
  are suggestions only** (`SuggestFerries`: each section drawn with its ways as numbered
  magenta lines, `mapread.DrawWays`, and the model names the ones that cross water):
  measured, it finds most island crossings but about half of what it flags is land, so the
  review confirms each one. **Places match lore entries** (`MatchLore` in the review,
  `MatchMapLore`/`ApplyLoreMatches` for a map): an exact title or key needs no model;
  otherwise `prompt.LoreCandidates` offers up to three entries by distinctive shared words and
  the model judges them in batches; it may only choose a spelling the entry uses, one entry
  links one place, and a place's own description is kept.
- **The vision extras suggest; the user keeps** (M16; `app/visionextras.go`, one prompt file
  each). All gated by `SettingsService.vision`, all capture without the image:
  `SuggestExpression` pre-fills an unlabelled expression's field (a grammar enum of the
  character's labels) and the user assigns it; `ReadBackdrop` suggests a description, indoors
  and spots for the Map panel's fields, saved as any edit (sentences about the picture or a
  viewer are dropped); `ReadPortraitOutfit` stores the detailed outfit tags and seeds the
  tracker's outfit only when nothing tracks it (`seedCardState`), like "Read the portrait";
  `FleshOut` sends the picture with the card (`withPicture`); `CheckExpressions` warns where an
  expression image differs from the appearance tags or its label and changes nothing.
