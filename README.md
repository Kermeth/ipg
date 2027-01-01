# ipg

**Long-form roleplay with a language model that remembers.**

ipg is a desktop app for playing stories with characters run by a language model. You make a
world, write or import its characters, and play. The app itself keeps track of what happened,
who saw it, where everyone is and what time it is, so the story holds together long after its
opening has left the model's context.

![The chat screen: place and time on top, the transcript, and the scene panel on the right](docs/images/chat.png)

- **Bring your own model.** It works with any OpenAI-compatible server, local or hosted. It was
  built around [KoboldCpp](https://github.com/LostRuins/koboldcpp) and a mid-sized local model
  with 16k of context.
- **Your data stays yours.** There is no account and no telemetry. Worlds live in one SQLite file
  on your computer, and the story is sent only to the model server you choose.
- **Works with SillyTavern files.** Character cards, World Info lorebooks and chat-completion
  presets can be imported.
- **English and Spanish** interface. The story can be in any language your model writes.

> **This is an early version.** It works and it backs your stories up, but few people have used it
> yet, so expect some rough edges. Bug reports and ideas are very welcome in the
> [issues](https://github.com/Kermeth/ipg/issues).

[Install](#install) · [Getting started](#getting-started) · [Features](#features) ·
[Your data](#your-data) · [Development](#development) · [**Usage guide**](docs/guide.md) ·
[Changelog](CHANGELOG.md)

## Install

You need:

- **Windows 10 or 11, or Linux.** Both work. The ready-made downloads are for Windows; on Linux,
  [build it from source](#build-from-source).
- **A model server** with an instruct model: KoboldCpp or another OpenAI-compatible server on
  your computer, or a hosted service such as OpenRouter. ipg does not include a model and never
  starts the server for you.
- **An embeddings model** on that server (optional, recommended). With one, memories are found
  by meaning as well as by keyword.

**On Linux,** follow [Build from source](#build-from-source), then come back to
[Getting started](#getting-started).

**On Windows,** get ipg from the [Releases](https://github.com/Kermeth/ipg/releases) page:

| File | What it is |
|---|---|
| `ipg-amd64-installer.exe` | The installer. It installs for your account only, needs no administrator rights, and fetches Microsoft's WebView2 runtime if it is missing. |
| `ipg.exe` | The app on its own; runs without installing. |
| `SHA256SUMS.txt` | Checksums, to verify your download. |

The builds are not code-signed yet, so Windows SmartScreen may say "Windows protected your PC".
Choose **More info**, then **Run anyway**.

## Getting started

1. **Connect a model.** Until one answers, the first screen shows how: start KoboldCpp on your
   computer and choose **Check again**, or paste an OpenRouter key and pick a model. For another
   server or address, use **Settings**.
2. **Choose Play now** on *The Marches of Valdoria*, a ready-made fantasy world with a map, lore and
   two characters. It comes in English and in Spanish (*Las Marcas de Valdoria*).
3. **Name your character** and choose **Begin the story**. The narrator sets the opening scene.
4. **Write what you do or say.** The app picks who answers; to choose yourself, click a character
   or start your message with `@Name`.

**When you want a world of your own:**

1. **Create a world.** A name and a line or two about it are enough.
2. **Add characters.** In **Cast**, write them, import SillyTavern cards, or have the model write
   one from an idea.
3. **Add places and lore** (optional) in **Map** and **Lore**.
4. **Begin the story** in **Chat**, as before.

Once you have worlds of your own, the ready-made one is still in the world list, under **Add**.

The [usage guide](docs/guide.md) covers every screen, with screenshots and recordings.

## Features

### Memory that lasts

As you play, the app turns the story into short events: what happened, how much it matters and
who witnessed it. Before each reply it recalls the events that matter now and leaves out the
older messages they cover. That is how a long story fits in a small context.

**Characters know only what they witnessed.** If a secret is told while someone is out of the
room, or quietly at the other end of it, it stays out of that character's replies.

![The Memory tab: events with their importance, time, place and witnesses](docs/images/memory.png)

<details>
<summary>How memory works</summary>

- **Extraction.** After every 8 story messages in a scene, and when a scene ends, a background
  model call extracts structured events from the new messages.
- **Witnesses.** By default these are the player and everyone present during those messages. When
  people are in different parts of a place, quiet events are witnessed only by those in the same
  part.
- **Recall.** Events are found by full-text search (SQLite FTS5) and, with an embeddings model,
  by vector similarity. The two lists are merged with reciprocal rank fusion, then re-ranked by
  importance, persistence and recency. The latest events are always included.
- **Making room.** Messages covered by events are left out of the prompt, except the most recent
  ones.

</details>

### A world with places and time

Places sit on a map, joined by routes with travel times. Every scene has a place and the people
present in it. Travelling ends the scene, moves you and your chosen companions, advances the
story clock and opens a new scene where you arrive. A place can hold a map of its own, such as an
apartment's rooms or a dungeon, and your model can invent one from an idea. The map can grow by
itself as the story mentions places from your lorebooks.

![The map, with places joined by routes and the people at the selected place](docs/images/map.png)

### Characters who carry on without you

When a scene changes, characters elsewhere get on with their own lives. They remember what they
did, may move to another place, and may bring it up when you meet again. Rumours can reach you
as hooks for the next scene.

### Story state kept by the app

After each reply, the app updates the clock, who is present and where they stand, and each
character's outfit, inventory, mood and relationships, along with the story's open threads. The
model proposes the changes; the app checks and applies them. You can edit any value by hand, and
regenerating, editing or deleting the latest reply undoes its update.

### Light dice

When an outcome is uncertain, the model can ask for a roll of 2d6. The app rolls, so the model
cannot invent the result. Your own rolls wait for you.

| Total | Result |
|---|---|
| 10 or more | Success |
| 7 to 9 | Success at a cost |
| 6 or less | Failure |

Difficulty adds 1 (easy) or takes 1 away (hard), and the character's matching strengths and
weaknesses adjust the roll by up to 2 either way. Regenerating a reply gives the same dice, so a
bad roll cannot be retried away.

### SillyTavern import

- **Character cards** (PNG or JSON, V1 to V3). One model call sorts the card into the app's
  fields, moves its world information into a lorebook and turns its backstory into memories. The
  original text is kept and can be restored.
- **World Info lorebooks** (JSON).
- **Chat-completion presets.** The app tells you which parts of a preset it cannot use.

### Speed

A reply takes as long as your model takes. Memory, story state and off-screen life each need
extra model calls, but those run in the background while you read or write, and give way the
moment you send.

## Your data

Everything is in `%APPDATA%\ipg\` on Windows, or `~/.config/ipg/` on Linux.

- **Your worlds** are in `ipg-rp.db`.
- **Moving or backing up a world:** export it from the world list as a single JSON file, and
  import it on the other computer. Exports never include API keys or settings.
- **Automatic backups:** when an update changes the database's layout, the app first copies the
  database to the `backups` folder and keeps the last three copies. To go back, close the app and
  copy one over `ipg-rp.db`.
- **API keys** are encrypted for your account: with DPAPI on Windows, or a key held in the desktop
  keyring on Linux. If Linux has no keyring, the key is stored as plain text and Settings warns
  you. If you copy the database to another account or computer, you will need to enter the key
  again.

## Development

ipg is a [Wails 3](https://v3alpha.wails.io/) app with a Go backend and a Svelte 5 + TypeScript
frontend.

To report a problem or send a change, see [Contributing](CONTRIBUTING.md).

### Build from source

You need Go 1.25+, Node 20.19+ (or 22.12+) and the Wails CLI in the version `go.mod` uses:

```
go install github.com/wailsapp/wails/v3/cmd/wails3@v3.0.0-beta.10
```

On Linux you also need the GTK and WebKitGTK development packages; `wails3 doctor` lists what is
missing. Then, from the repository root:

```
wails3 dev          # run with hot reload
wails3 task build   # release build, into bin/
wails3 task run     # run the built app
```

The task runner is part of the Wails CLI, so `task` needs no separate install. Build through
`wails3` on Windows: the exe from a plain `go build` crashes on start.

### Test

```
go test ./internal/...

cd frontend
npm ci
npm run check
npm run test
```

These need no model. Use `./internal/...` rather than `./...`, which fails on the iOS
scaffolding. To run the live tests of the model client, point them at a server:

```
# bash
IPG_LLM_URL=http://localhost:5001 go test ./internal/llm/ -run Live -v

# PowerShell
$env:IPG_LLM_URL = "http://localhost:5001"; go test ./internal/llm/ -run Live -v
```

For hosted servers, `IPG_LLM_KEY`, `IPG_LLM_MODEL` and `IPG_LLM_EMBED_MODEL` can be set too.

### Find your way around

| Path | Contents |
|---|---|
| `internal/app` | The services the frontend calls |
| `internal/` (the rest) | One package per concern: storage, model client, prompt, memory, lore, dice and more |
| `frontend/src` | The Svelte interface |
| [`docs/design/`](docs/design) | How each feature works and why; read the relevant file before changing one |
| [`CLAUDE.md`](CLAUDE.md) | Architecture, package map and the rules the code must keep |

## Acknowledgements

The memory design follows [VectFox](https://github.com/KritBlade/VectFox). The shape of the
world (places, the people at them, and scenes with a cast) follows
[Yozakura](https://github.com/mistval/yozakura).

Both are great projects and worth a look. ipg is written from scratch and does not use their code,
but the ideas started there, and so did the default weights that rank memories, which are VectFox's.

## Licence

MIT. See [LICENSE](LICENSE).
