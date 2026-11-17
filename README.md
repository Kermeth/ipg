# ipg

Long-form roleplay with a language model that remembers. Write a world, import or write its
characters, and play. The app keeps track of what happened, who saw it, where everyone is and
what time it is, so the story holds together long after the opening scene has left the
model's context.

It runs locally. There is no account and no telemetry, and everything stays in a SQLite file on
your machine. It talks to any OpenAI-compatible server. It was built around
[KoboldCpp](https://github.com/LostRuins/koboldcpp) and a mid-sized local model with 16k of
context.

## Features

**Memory.** After every 8 story messages in a scene, and when a scene ends, a background model
call extracts structured events from the new messages. Each event records a summary, its
importance and its witnesses. Before each generation, the app recalls events by full-text
search (SQLite FTS5) and, when an embeddings model is configured, by vector similarity. The two
result lists are fused with reciprocal rank fusion and re-ranked by importance, persistence and recency. The
latest events are always included. Messages that extracted events cover, other than the most
recent ones, are left out of the prompt.

**Witnesses.** An event's witnesses default to everyone present in the scene during the messages
it covers, plus the player. A character's prompt includes only events that character witnessed.
When the people in a place are in different parts of it, quiet events are witnessed only by
those in the same part.

**Map and scenes.** Locations sit on a map and are joined by connections with travel times in
minutes. Each scene has a location and a cast of present characters, and presence is recorded
per message. Travel ends the scene, moves the player and the chosen companions, advances the
clock by the shortest route and opens a scene at the destination. Locations can be created
automatically from lorebook entries when the story mentions them.

**Trackers.** The app stores the story clock, presence, positions within the scene, each
character's outfit, inventory, mood and relationships, and open story threads. After each
reply, one grammar-constrained model call proposes changes, which the app validates and applies.
The latest update is undone when a reply is regenerated, edited or deleted. All tracker values
can be edited by hand.

**Off-screen activity.** Once per scene change, one model call writes events for up to 5 absent
characters, witnessed only by them, and may move them between locations other
than the player's. While few threads are open, it can also add a rumour as a story hook.

**Dice.** The model requests a roll with an inline marker, and the app rolls 2d6: 6 or less is a
miss, 7 to 9 a partial success, 10 or more a full success. Difficulty (easy +1, normal 0, hard −1)
and the roller's matching strength and weakness tags adjust the roll, with tags capped at ±2 in
total. A roll for the player stops the turn
until the player rolls. Rolls are derived from the world seed, the message index and the roll's
position in the message, so regenerating a reply produces the same roll.

**SillyTavern import.** The app imports character cards (PNG or JSON, V1 to V3), World Info
lorebooks and chat-completion presets. On import, one model call sorts a card's text into the
app's fields, moves its world information into a lorebook and turns its backstory into memory
events. The original card text is kept and can be restored.

## Installing

ipg runs on Windows 10 and 11. Download `ipg-amd64-installer.exe` from the
[Releases](https://github.com/Kermeth/ipg/releases) page and run it. It installs for your
account only, with no administrator prompt, and fetches Microsoft's WebView2 runtime if
Windows lacks it. `ipg.exe` on the same page runs without installing.

The builds are not code-signed yet, so Windows SmartScreen may say "Windows protected your PC".
Choose **More info**, then **Run anyway**. Each release lists the SHA-256 of its files in
`SHA256SUMS.txt`, so you can check your download first.

Other systems are not supported yet. The code is cross-platform, but nobody has tested it there.

## Requirements

- An OpenAI-compatible chat server with an instruct model. The default is KoboldCpp at
  `http://localhost:5001`. A hosted endpoint works too: give it an address, an API key and a
  model name.
- Optional, but recommended: an embeddings model on the same server, for recall by meaning
  rather than by keyword alone. With KoboldCpp, load one alongside your chat model.
- Building from source needs Go 1.25+, Node 20.19+ (or 22.12+) and the
  [Wails 3](https://v3alpha.wails.io/) CLI (`wails3`).

The app never starts or manages your model server. Start it yourself with whatever model and
GPU settings suit your machine, then point ipg at it in **Settings**.

## Getting started

The [usage guide](docs/guide.md) walks through every screen with screenshots and recordings.
In short:

1. Start your model server, then open **Settings**, enter the server address and choose
   **Save and connect**.
2. Create a world. A line or two describing it is enough.
3. In **Cast**, create characters or import SillyTavern cards. Mark the one you play with
   **Play as this character**.
4. Optionally, draw some places on the **Map** and add lorebooks in **Lore**.
5. In **Chat**, choose **Begin the story**. The app picks where the story opens and who is
   there, and then the narrator sets the scene.

From then on, write what you do or say. Click a character, or start a message with `@Name`,
to choose who answers. Otherwise the app decides. **Let them talk** lets the characters who are
present answer each other for a few replies.

To try the app without writing a world first, add one from **Ready-made worlds** in the world
list. *Las Marcas de Valdoria* is a classic fantasy world in Spanish, with a map, lore and two
characters. Create your own character in **Cast**, then choose **Begin the story**: the box
already holds a suggested opening.

Your data lives in `%APPDATA%\ipg\ipg-rp.db`. To move a world between machines or keep a
backup, export it from the world list as a single JSON file. When an update changes the
database's layout, the app first copies the whole database to `%APPDATA%\ipgackups\`, and
keeps the last three of these copies. To go back, close the app and copy one over
`ipg-rp.db`.

An API key for a hosted server is stored encrypted with Windows' DPAPI, so only your Windows
account on this computer can read it. A database copied to another account or computer
keeps everything except the key: Settings asks you to enter it again. World exports never
include keys or settings.

## Building

```
wails3 dev                    # development, with hot reload
wails3 task build DEV=false   # production build -> bin/ipg.exe
wails3 task run               # run the built binary
```

The task runner is built into the Wails CLI, so `task` doesn't need a separate install.

## Tests

```
go test ./internal/...
cd frontend && npm run check && npm run test
```

The prompt builder, memory ranking, tracker parsing, lore activation, dice and map code are all
pure, and their tests run without a model. Tests that need a live server are skipped unless you
point them at one:

```
IPG_LLM_URL=http://localhost:5001 go test ./internal/llm/ -run Live -v
```

`IPG_LLM_KEY`, `IPG_LLM_MODEL` and `IPG_LLM_EMBED_MODEL` are optional, for hosted endpoints.

## A note on speed

Everything runs on your hardware, so a reply takes as long as your model takes. Background
work (updating trackers, extracting memories, the off-screen pass, embedding) runs only while
you're reading or writing. It gives way the moment you send, so it never holds up a reply.

## Acknowledgements

The memory design follows [VectFox](https://github.com/KritBlade/VectFox). The shape of the
world (places, the people at them and scenes with a cast) follows
[Yozakura](https://github.com/mistval/yozakura).

## Licence

MIT. See [LICENSE](LICENSE).
