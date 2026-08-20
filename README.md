# ipg

A single-player tabletop RPG driven by a local language model. No account, no network, no
telemetry: the game talks to a [KoboldCpp](https://github.com/LostRuins/koboldcpp) server you
run yourself, and everything it remembers stays in a SQLite file on your machine.

You write a world. Four agents play in it — a Narrator, the characters, a referee for skill
checks, and a record-keeper — while a Go engine owns the dice.

## What makes it different

**The dice are not the model's to roll.** Every outcome is decided by deterministic Go code
from a campaign seed and the turn number, so a session replays identically and the model can
never quietly decide you succeed. It classifies and it narrates; it does not adjudicate.

**A character is its tags.** There are no stats. Permanent tags are traits, everything else is
a condition picked up in play, and each is worth exactly ±1 on a 2d6 roll banded as
`6-` miss, `7-9` partial, `10+` full. Wound a bandit and the next attack against it really is
easier — you can see the arithmetic.

**The referee commits before the dice.** It states what a miss, a partial and a full success
each cost *without knowing which will happen*, so it cannot soften a failure after the fact.

**Your world rules can bite.** "Magic is chaotic" is not just prose the model reads. Attach a
rider and the engine applies a penalty to every magic check and a wild surge on a miss,
whether or not the model was paying attention.

**Characters only know what they saw.** Facts record their witnesses. An NPC who was not there
has the knowledge absent from their prompt entirely, so they cannot reveal it however you
question them — and telling them is what makes them know. Secrets come from the data model,
not from the model choosing to play along.

**The world moves without you.** Let time pass and every open goal advances a beat off-screen.
You are not told what happened. Ask someone who was there.

## Requirements

- [KoboldCpp](https://github.com/LostRuins/koboldcpp) running with an **instruct** model
  loaded. Anything that follows instructions reasonably will do; development used a 26B MoE at
  Q4 on consumer hardware.
- Go 1.25+ and Node 20+ to build.

The app never launches or manages KoboldCpp. Start it yourself with whatever model and GPU
settings suit your machine, then point ipg at it in Settings (default `http://localhost:5001`).

## Running it

```
wails3 dev          # development, with hot reload
wails3 task build   # production build -> bin/ipg.exe
wails3 task run     # run the built binary
```

`task` is not required separately: the runner is embedded in the Wails CLI.

## Tests

```
go test ./internal/...
cd frontend && npm run check
```

The rules engine, memory assembly and canon budgeting are pure and test without a model
running. Tests that need a live server are skipped unless you point them at one:

```
IPG_KOBOLD_URL=http://localhost:5001 go test ./internal/agents/ -run Live -v
```

Those exist because the documentation and the real server have disagreed more than once.

## A note on speed

Everything runs on your hardware, so turns take as long as your model takes. On a 26B Q4:
plain narration around 5 seconds, a skill check around 12, and a scene-end record around 9.
The app never fires an agent it does not need, and narration streams so the first words arrive
while the rest is still being written.

## Licence

MIT. See [LICENSE](LICENSE).
