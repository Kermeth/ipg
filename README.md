# ipg

Long-form roleplay with a language model that remembers. Write a world, import or write its
characters, and play. The app keeps track of what happened, who saw it, where everyone is and
what time it is, so the story holds together long after the opening scene has left the
model's context.

It runs locally. There is no account and no telemetry, and everything stays in a SQLite file on
your machine. It talks to any OpenAI-compatible server. It was built around
[KoboldCpp](https://github.com/LostRuins/koboldcpp) and a mid-sized local model with 16k of
context.

## What makes it different

**It remembers events, not just transcript.** Every few messages, a background pass turns the
chat into short, structured events: what happened, how much it mattered, who was there. When a
character answers, the events most relevant to the moment are recalled by keyword and by
meaning, together with the latest ones. Old messages that events already cover leave the prompt,
so a long story doesn't crowd out the scene in front of you.

**Characters know only what they saw.** Every event records its witnesses, and a character can
recall only events they witnessed. Whisper something across the room and the people at the far
table never hear it. Tell someone a secret later and from then on they know it. Characters
change through what they remember, not through a summary rewritten every turn.

**The world is a place, not a backdrop.** Locations sit on a map, joined by ways that take
minutes or hours to travel. A scene happens somewhere, with a cast who are present, and people
come and go. Travel moves you and your companions, moves the clock and opens a new scene. The
map can grow by itself from your lorebooks as the story reaches the places they describe.

**State belongs to the app, not to the prose.** The time of day, who is here and where they
stand, what each character wears and carries, how they feel about each other, and the open
threads of the story are all kept by the app. The model never has to write a status block. A
small pass after each reply updates them, every update can be undone, and you can edit any of
them by hand.

**The world moves while you're away.** Once per scene change, one inexpensive pass lets the
characters who aren't with you get on with their lives. It writes events only they witnessed,
and sometimes a rumour you might overhear. Nobody walks into your scene off-screen.

**The dice are light, and they aren't the model's to roll.** When an outcome is in doubt, the
model asks for a 2d6 roll and the app rolls it: a miss, a partial success or a full success,
adjusted by a character's strengths and weaknesses. If it's your roll, the turn stops and you
roll. The dice come from the world's seed, so regenerating a reply gives the same result.

**It works with what you already have.** It imports SillyTavern character cards (PNG or JSON,
V1 to V3), lorebooks and chat-completion presets. An imported card is sorted into clean fields
in one model call, and the original text can always be put back.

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

Your data lives in `%APPDATA%\ipg\ipg-rp.db`. To move a world between machines or keep a
backup, export it from the world list as a single JSON file.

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
