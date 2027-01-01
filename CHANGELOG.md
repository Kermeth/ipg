# Changelog

Each release's section here becomes its release notes (`.github/workflows/release.yml`).

## 0.5.0

Maps inside maps: an apartment with rooms, a city with buildings, a dungeon to walk through.

The first start updates your stories' database, and backs it up first.

**Places inside places**

- Any place can have a map of its own. On the **Map** tab, double-click a place or press **Open
  its map**, and add its rooms or buildings there. **Is inside** moves a place you already have.
- A blue badge marks each place with a map inside. Click it to open that map.
- Moving to another room starts a new scene, like any journey, without the title card.
- Each place can have its own picture under its map, such as a floor plan.
- Two places may share a name: the story keeps one apartment's kitchen apart from another's.
- Deleting a place keeps what was inside it, on the map above.
- Press **Del** to delete the selected place.
- Your worlds stay as they are until you put something inside a place.

**Places from an idea**

- **Invent…** on the **Map** tab asks your model for one place or a small map, such as a dungeon of
  up to 14 rooms. **Invent its inside** fills a place you already have.
  A home gets its kitchen and bathroom before a balcony, and everyday rooms have everyday names.
- You read and change everything first. Nothing is on the map until you add it, and one button
  takes it back.

**Going there**

- Send a message that goes to a place and ipg asks whether to take you there, with a tick for each
  person coming along, or to stay. It never moves you by itself.
- Say you go somewhere the map does not have ("I went to the train station") and it offers to add
  it and take you there. You can correct the name and choose its map first.
- A place added that way gets its description from how the narrator showed it, once you carry on.
- **✨ Describe** on the **Map** tab suggests a description for any place from the story so far and
  your wish, or reworks the one it has. Nothing changes until you use it and save.
- You can also choose who comes along when you travel from the map.
- The travel list shows nearby places first.

**Lore and new scenes**

- Places your lorebooks put inside others appear on the right map. For lore read before this
  version, press **Read again** on the **Map** tab. Places already on the map do not move.
- A new scene can open somewhere new inside a place, such as the cellar of the tavern.

## 0.4.1

- When the story calls a place by another name ("Old Mill", "Abandoned Mill"), the **Memory**
  tab asks if they are the same instead of only offering a second place.
- **Write for me** no longer loses what you had typed: **Put my text back** returns it.
- A character or place whose name ends in a quotation mark (Bob "Ace") no longer breaks the
  passes that track the story and remember it.

## 0.4.0

An easier first ten minutes, on your own computer or online.

**Easier to start**

- **Connect a model** suggests three models by what your computer has, with direct downloads.
- Going online suggests two OpenRouter models, with what they roughly cost.
- On OpenRouter, replies see up to 32k tokens of context instead of 8k, unless **Preset** sets
  another size. Long stories cost more per reply; set a smaller size there to spend less.
- ipg notices by itself when your model has finished loading.
- **Begin the story** waits until a model is connected and says so, and a failed opening leaves
  the world as it was.
- In *The Marches of Valdoria*, the newcomer at the door is you.
- After your first opening scene, short tips say what to do next.
- **Cast** in a new world offers ways to add someone, instead of opening your own sheet.
- `@Garrik` is enough to address Garrik Coldwind, and `@Narrator` works before a longer line.
- **Preset** no longer shows a wrong context size while it asks the server.

**Faster**

- Typing stays quick in a long chat.
- Searching a long story is faster.

**Memory**

- When you ask a character a direct question, what they remember about it comes first.

## 0.3.0

An easier start, worlds with rules of their own, and stories that are harder to lose.

**Getting started**

- The first screen shows how to connect a model, on your computer or online, until one answers.
- The ready-made world now comes in English too: *The Marches of Valdoria*.
- With no worlds yet, the ready-made world comes first, with a **Play now** button.
- The app starts in your system's language the first time you open it.
- OpenRouter says so when the key is refused or no chat model is chosen, instead of
  "Connected".
- Settings shows the result of **Save and connect** right under the button.

**Worlds**

- A world's name and description can be edited after it is created.
- **World rules**: what is always true in a world, one per line, such as *Dragons can only be
  killed with a Dragonlance*. They are in every reply, where the
  model follows them more reliably than in the description.

**Your stories are safer**

- Updating from 0.2.0 keeps your worlds: ipg copies them before changing how they are stored.
- ipg copies all your worlds once a day. **Settings → Backups** lists the copies, restores one
  or makes one now.
- A deleted world can be brought back.
- If the file with your worlds will not open, ipg says so and offers the copies, instead of not
  starting.
- A deleted message can be undone for a few seconds.
- What you were typing is still there after you look at another screen or close the app.
- Opening ipg twice shows the window already open, rather than two windows on one story.

**Finding your way back**

- **Search the story** (🔍 or Ctrl+F) finds words in any scene and goes to the line.
- **Save the story as text** writes the whole story to a file you can read anywhere.
- ipg can tell you when a new version is out. It asks first, and only checks if you say yes.

## 0.2.0

Characters with a life of their own, steadier memory, and corrections that stay put.

**Characters**

- Characters away from you pursue their own goals, and act on what others did to them. When
  you come back, someone may bring up what happened while you were gone.
- What characters know follows what they saw: private goals, feelings and events they missed
  stay out of their replies. Their opinion of you keeps the reasons behind it.
- People the story keeps mentioning, even just as "the innkeeper", are suggested for the cast.
- People in your lorebooks can join the cast when the story first names them, and any lore
  entry can become a character.

**Scenes and trackers**

- A new scene starts from memory instead of the last scene's transcript.
- You pick who comes into the next scene, and its suggestions are more varied.
- Clothes are tracked piece by piece: worn, open or taken off, and where.
- Your own corrections to trackers, threads and the clock survive undo and regenerating.
- A failed or empty regeneration leaves the original reply and the world as they were.
- The model is reminded to ask for a roll when you attempt something.

**Writing**

- Overused phrases are held back, with a list you can edit in Settings.
- Replies keep to the story's language, and one that runs out of room ends on a whole sentence.

**Fixes**

- Stopping a new reply keeps what was already written. It used to be lost, with a message
  about local data.
- When the model server fails, the app shows what the server said.
- Screens no longer wait while a reply is being written.
- The app opens in your chosen language, instead of English until you opened Settings.
- Story requests work with Gemini on OpenRouter.

There is also a usage guide with screenshots, and the app can be built from source on Linux.

Your worlds are kept. The database is backed up before it is updated.

## 0.1.0

The first public release.

- Long-form roleplay on any OpenAI-compatible server, built around KoboldCpp and a local model
  with 16k of context. OpenRouter and other hosted endpoints work too.
- Memory: events extracted from the chat, recalled by keyword and meaning, and scoped to who
  witnessed them. Each ended scene gets a summary.
- A world of places on a map, scenes with a present cast, travel, a story clock, and
  characters who live on off-screen.
- Trackers kept by the app: outfit, inventory, mood, relationships, positions and open
  story threads. The latest update is undone when a reply changes.
- Light 2d6 dice that the model asks for and the app rolls.
- Characters who change with the story, beside their cards.
- SillyTavern import: cards (V1 to V3), World Info lorebooks and chat-completion presets.
- Image prompts to copy into InvokeAI, and reading portraits, backdrops and maps with a vision
  model.
- English and Spanish, with a ready-made Spanish world.
- API keys are stored encrypted for your Windows account, and the database is backed up
  before an update changes its layout.
