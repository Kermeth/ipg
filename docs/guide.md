# Using ipg

A walk through the app, from an empty world to a story with a few scenes behind it. Every
picture here is from a real session: a debug build driven by Playwright against KoboldCpp
with a local 26B model and an embeddings model, playing a small world made for this guide.
What the model wrote is left as it came out, rough edges and all.

- [Connecting to a model](#connecting-to-a-model)
- [Worlds](#worlds)
- [The map](#the-map)
- [Characters](#characters)
- [Lore](#lore)
- [Playing](#playing)
- [Dice](#dice)
- [Trackers and the story state](#trackers-and-the-story-state)
- [Scenes and travel](#scenes-and-travel)
- [Memory](#memory)
- [Presets](#presets)
- [Background work](#background-work)
- [Settings](#settings)

## Connecting to a model

Start your model server first; ipg never starts one for you. While none answers, the first
screen shows **Connect a model**, with the steps for KoboldCpp on your computer or for a model
online through OpenRouter. For anything else, open **Settings** (top right) and fill in
**Model server**:

- **Connection** is a quick switch between three profiles: **Local**, **OpenRouter** and
  **Custom**. Each keeps its own address, key and models, so switching loses nothing. The
  same switch sits in the header, next to the connection chip.
- **Server address** is any OpenAI-compatible endpoint. For KoboldCpp it is
  `http://localhost:5001`.
- **API key** is only for hosted servers. It is stored encrypted for your Windows account
  and never shown again: leave the field blank to keep the stored one.
- **Chat model** and **Embeddings model** can stay on *Server default* for KoboldCpp, which
  serves whatever it has loaded. OpenRouter needs a chat model chosen; ipg
  suggests two, with what they roughly cost. An embeddings model is optional but makes recall
  work by meaning, not only by keyword.

Choose **Save and connect**. The chip in the header turns green and names the server.

![Settings: the model server section](images/settings.png)

Further down, Settings has the interface language, transcript colours, the list of
overused phrases the model is kept from repeating, and the log folder.

## Worlds

The first screen lists your worlds. A world holds everything: its map, characters, lore,
story and memory.

- **New world** needs a name and a line or two about it. The description is in every
  prompt, so say what kind of place it is and what is going on.
- **Edit** on a world, or the pencil beside its name inside it, changes its name, description
  and **World rules** at any time. The next reply uses them.
- **Ready-made worlds** builds an example world with a map, lore and characters. It asks for
  your character's name when you begin.
- **Import world…** reads a world exported from ipg (one JSON file). Export and delete sit
  on each world in the list.

**World rules** are what is always true, one short rule per line: *Dragons can only be killed
with a Dragonlance.* They hold whatever anyone tries, even on a great roll, and the model
follows them better there than in the description. It can still slip now and then: regenerate the reply, or
word the rule more plainly. Every rule costs a few tokens in every reply, so with 16k of context
keep to about ten. What goes where:

- **Description**: what the world is like.
- **World rules**: what is always true.
- **Lore**: details that only matter when they come up.

![The world list with a new world being written](images/worlds.png)

## The map

The **Map** tab holds the places of your world and the ways between them.

- **Add place**, then fill in its name and description in the side panel. The model reads
  the description whenever a scene is there.
- **Parts of this place** names its spots (bar, hearth, back room). The story adds more as
  people move around, and memory uses them: a quiet word at the hearth is not heard in the
  back room.
- **Indoors** decides whether the stage is lit by lamps or by the sky at night.
- **Ways**: pick a place under **Connect to…**, set the minutes and **Connect**. Travel takes
  the quickest route and moves the clock by that much.
- Drag places to arrange them, drag the background to pan and scroll to zoom. **Tidy layout**
  spreads them out for you and can be undone.
- **Del** deletes the selected place, after asking.
- **People here** lists who is at the selected place.

![The map, with the tavern selected and its badge for the map inside](images/map.png)

You do not have to draw every place by hand. With **Grow from lore** on, places in your
lorebooks are added to the map when the story first mentions them. **From an image…** reads
a map picture with a vision model, and **Match with lore** links places to lore entries.

### Places inside places

Any place can hold a map of its own: an apartment its rooms, a city its buildings, a dungeon its
chambers. Double-click a place, or select it and press **Map its inside**, and add places
there as on the world map. A blue badge marks a place with a map inside; click it to open the
map, and use the trail at the top to go back out.

![Opening the map inside the tavern, picking a room and going back out](images/nested-map.gif)

- A small arrow marks the rooms that lead out. A room added by hand gets such a way; remove it
  for a room you can only reach through its neighbours.
- **Is inside** in the side panel moves a place, and everything in it, onto another place's map.
- **Set picture** puts a picture under the open map, such as a floor plan.
- Two places may share a name: the story tells one apartment's kitchen from another's.
- Deleting a place keeps what was inside it, one map up.
- Places your lorebooks put inside others go on the right map. For lore read before version
  0.5.0, press **Read again**. It asks the model about every entry, so a big lorebook takes a while.

### Inventing places

**✨ Invent…** makes places from your idea: one place, or one with a small map inside, of up to 14
rooms. **✨ Invent its inside** in the side panel fills a place you already have; leave the idea
empty to go by its name and description.

![Rooms made for the tavern, to review before adding them](images/map-invent.png)

Nothing is on your map yet. Change names and descriptions, untick rooms you do not want (those
beyond them stay reachable), or **Try again**. **Add to the map** stores it, and **Undo last
additions** takes it back, except a place somebody is in.

Name the rooms you want ("a messy flat with two bedrooms and a home gym"), and pick a bigger size
for more than the basics. Whoever or whatever lives there is only in the descriptions: no
characters are made.

## Characters

The **Cast** tab lists everyone in the world. One of them is you: the character marked
**You play**. Set your own name and description first; every character sees it.

While you are the only one there, the tab opens with the ways to add someone:

- **New** opens an empty card.
- **Import card** reads SillyTavern character cards (PNG or JSON, V1 to V3). One model call
  sorts the card into the app's fields, turns its backstory into memories only that
  character holds, and moves what it says about the world into a lorebook of its own. The
  original text is kept, and **Revert** puts it back.
- **✨ From an idea** writes a whole character from a sentence. Give it a name if you have
  one, where they live and who they are tied to. **🎲 Surprise me** rolls a role, a want, a
  flaw, a quirk, a secret and a voice to build on, without asking the model.

![A character idea, with rolled ingredients](images/cast-idea.png)

**Write the card** shows the result for review before anything is saved. Each field can be
changed, reworked by instruction (**✎ Rework**), or tested by talking to the character
(**Interview**). **Add to cast** keeps them; **Write again** tries another.

![The card the model wrote, ready for review](images/cast-review.png)

The editor holds the card:

- **Core** is one line of who they are and how they talk. It is repeated at the end of every
  prompt they are in, which keeps them themselves in long stories.
- **Description**, **Personality** and **Example dialogue** are the card proper.
- **✨ Flesh out** expands a thin card, keeping everything it already says.
- **Bonds** are who they are to others before the story starts (siblings, old friends, the
  player's maid).
- **Dice** strengths and weaknesses add or take one from a roll each (two at most).
- **Expressions** are portraits per mood; the face shown follows the tracked mood.

![The character editor](images/cast-editor.png)

**Image prompts** writes prompts for an image tool (portrait, stage sprite, expressions) from
the character's appearance and what they are wearing now. Copying a prompt calls no model,
so it works with the model server unloaded.

![Image prompts for a character](images/image-prompts.png)

## Lore

The **Lore** tab holds lorebooks: entries that enter the prompt when the story mentions their
keys. **Import World Info…** reads SillyTavern World Info JSON, or a card's character book.

Each book has its own settings: how many recent messages it scans, how many tokens it may
use, and the similarity threshold for entries that activate by meaning when an embeddings
model is loaded. **Test activation** shows which entries a line would bring in, and why.

![A lorebook, with a test line activating two entries](images/lore.png)

## Playing

Go to **Chat** and choose **Begin the story**. The app decides where the story opens and who
is there (that is app state, not the model's guess), then the narrator writes the opening
scene. The box above the button takes an optional wish for the opening ("at the harbour, the
morning after a storm"). Or skip it and just start writing.

![The chat: place and time on top, the stage, the transcript and the scene panel](images/chat.png)

From then on, write what you do or say and press Enter (Shift+Enter for a new line). Put
actions between asterisks and speech in quotes: `*I sit down.* "Evening."`

![A turn: the player writes, the tavern keeper answers](images/turn.gif)

**Who answers.** Click someone in the side panel, or start your message with `@Name`, to
choose; a first name is enough when only one person has it. **Ask the narrator** hands the turn to the narrator. Otherwise the app picks whoever
the message is for. Addressing someone who is not here brings them in.

The buttons under the box:

- **Regenerate** writes the last reply again. **‹ ›** on a reply moves between versions.
- **Continue** extends the last reply.
- **Write for me** drafts your next message in your character's voice. If you had typed
  something, **Put my text back** returns it.
- **Let them talk** lets the characters present answer each other for up to three replies,
  then it is your turn again. **Stop** ends it early.
- **🎲** rolls dice yourself (see below).
- **⌨** lists the keyboard shortcuts.
- **🔍** (or Ctrl+F) searches the story: type words said or done in any scene, and click a line to
  go to it. **Save the story as text…** there writes the whole story as a Markdown file.
- **Preview prompt** shows exactly what the next reply would send.

Every message has **Edit** and **Delete**, with **Undo** for a few seconds after a delete. Text
you have not sent stays in the box while you look at other screens, or close the app. A narrator's message has **Add to cast**, for a
person it invented whom you want to keep.

![Let them talk: the characters present answer each other](images/let-them-talk.gif)

The **stage** above the transcript shows who is present, lit by the place's backdrop and the
time of day, with the speaker in their colour. Drag its bottom edge to resize it, or hide it.

**Preview prompt** is built by the same code as a real turn: you see the speaker, the token
budget, how much history fits, the phrases kept out of the reply, and every block in order.

![The prompt preview](images/preview.png)

## Dice

Rolls are 2d6: 10 or more is a success, 7 to 9 a success at a cost, 6 or less a failure.
Difficulty (easy +1, normal 0, hard −1) and the roller's matching strengths and weaknesses
adjust it, two at most either way.

The model asks for a roll when an outcome is uncertain, and the app rolls. An NPC's roll
resolves on its own. A roll for you stops the turn: the dice wait for you, and the reply
goes on from the result. To roll on your own initiative, press **🎲** (or Alt+D, or type
`/roll <action>`), say what you attempt, pick a difficulty and tick the tags that apply.

![Rolling to talk the tavern keeper round](images/dice.gif)

The result is written into the transcript as a line the model and memory read. Rolls come
from the world's seed and the message, so a regenerated reply rolls the same dice.

## Trackers and the story state

After each reply, one short model call reads what changed, and the app applies it: the clock,
who is present, where everyone stands, moods, clothes and what they carry, how each
character sees you, and open story threads. The model never writes these into the story
text; they are app state, and you can edit any of them.

The **Scene** tab of the side panel shows the summary: your state, the last update, open
threads, who is in the scene and who is elsewhere. The **Trackers** tab shows everything, with
**Edit** on each person, the history of updates, and options for what is tracked.

![The Trackers tab](images/trackers.png)

When you change a message that the latest tracker update read, ipg undoes that update
when it saves the change. Earlier updates stay in place. If Regenerate or Continue fails,
the original reply and its effects stay in place. Pressing **Stop** keeps any new prose
already written. If you stop before any prose arrives, the original reply stays as it was.
Manual tracker edits are separate from automatic updates.

**Open threads** are hooks you know about: rumours, promises, mysteries, threats. The tracker
opens and closes them as the story goes, and you can add, resolve or drop them by hand.

## Scenes and travel

A scene is one place and the people in it. There are two ways to move on.

**Travel.** Click the **Place** chip at the top of the chat. Pick a destination (the time it
takes is shown), tick who comes along, and choose whether the narrator describes the arrival.
The clock moves by the quickest route, whoever lives there joins you, and a new scene opens.

You can also just say it. When you send a message that goes somewhere ("I walk into the kitchen"),
ipg asks first, with a tick for each person coming along. **Go to Kitchen** makes your message the
last thing said here, and the narrator then describes where you arrive. **Stay here** sends it as
usual. **Esc** takes you back to writing, with nothing sent. A message that only names a nearby
place is sent straight away, and the offer to go there waits below the story.

If the map does not have the place yet ("I went to the train station"), the offer is **Add Train
Station and go**: correct the name or choose which map it goes on first, and it is added with a way
from where you are. For this, and for a place further away, your message has to say you are going
there. It is read by its wording, in English or Spanish, so an unusual phrase can be missed; add
the place on the **Map** tab then.

A place added this way starts with no description. Once the narrator has shown it and you have
carried on, ipg writes one from what was told, along with its parts and whether it is indoors.
It keeps what lasts, such as the ticket office, and leaves out who was there and the weather. It
does this once, and never over a description you wrote.

For any place, **✨ Describe** on the **Map** tab suggests a description, or **Rework** improves the
one it has. Add a wish if you like ("half abandoned"). Use what you want of it, then save.

Going from room to room is a new scene too, but without the title card.

![Choosing where to go](images/travel.png)

**End scene.** For a time skip, a night's sleep or a change of pace. Say what should come
next if you like, pick how much time passes, then **Suggest openings** for three ideas drawn
from your story (a follow-up, an open thread, someone you have not met yet), or **Just
begin** from your note. Each idea says where it happens, how much later, and who is there;
it may bring a new place or a new person, which you can drop. **↻** rerolls one idea.

![Ideas for the next scene](images/new-scene.png)

A new scene opens with a title card, and the narrator sets it. The trail above the stage
lists earlier scenes; click one to read it, and **Previously** recalls how the last one ended.

![Starting a new scene](images/new-scene.gif)

## Memory

You do not manage memory; it runs in the background. After every 8 messages in a scene, and
when a scene ends, the app extracts events from the story: what happened, how important it
was, and who saw it. A character only remembers what they witnessed. Before each reply the
app recalls the events that matter for the speaker, by keyword and by meaning, and always
includes the latest ones. Older messages that events cover leave the prompt, which is how a
16k context holds a long story.

The **Memory** tab shows every event, with filters by character and kind. Each shows its
kind, its importance (★), whether it is *Lasting*, when and where it happened and who saw it.
Events can be edited, added by hand or deleted, and a *pinned* event is always recalled.

![The Memory tab](images/memory.png)

On the right:

- **Mentioned but unknown** lists people and places the story keeps naming that do not exist
  yet, with a button to add them. When a place looks like one you already have under another
  name, it asks whether they are the same.
- **Test recall** shows what a character would remember for the next reply, and why.
- **Options** set the memory budgets, how many messages stay word for word, whether the world
  moves off-screen between scenes, and whether characters grow from what happens to them.
- **Remember now** extracts what is left without waiting; **Summarise scenes now** writes
  the summaries of ended scenes.

![Testing what a character would recall](images/recall-test.png)

Between scenes, one short call says what characters elsewhere did meanwhile. Only they
remember it, and nobody walks into your scene off-screen.

## Presets

The **Preset** tab is the instruction set every reply is built from: who the model is,
narration style, prose rules, dice, mature content, the order of the context blocks, the
reply length and the samplers. Pick-one groups (such as the narration person) are radio
buttons; everything else is a checkbox. The bar at the top shows how much of the context the
instructions take.

![The built-in preset](images/preset.png)

**Import SillyTavern preset** reads a chat-completion preset and says what it cannot run.
**New from built-in**, **Duplicate** and **Reset to built-in** manage copies; the preset marked
*in use* drives every generation.

## Background work

Trackers, memory, scene summaries, character growth, the off-screen pass, the map and
embeddings all run in the background, one job at a time, only while you read or write. Send
something and they give way at once, so they never hold up a reply.

The **Activity** tab lists what they did this session and how long each took.

![The Activity tab](images/activity.png)

## Settings

Besides the model server, **Settings** holds:

- **Interface language** (English or Spanish). It changes the interface only; the story is
  written in whatever language your world and cards use.
- **Transcript colours**: palettes for narration and speech, or your own.
- **Overused phrases**: stock phrases kept out of replies. On KoboldCpp they are banned
  outright; elsewhere the reply is told to avoid them. With the second box on, phrases the
  latest replies keep repeating are added for as long as they keep repeating.
- **Backups**: ipg copies all your worlds once a day you use it. Restore a copy (everything goes
  back to that moment, and how things were is kept as another copy), make one now, or bring back
  a deleted world. The copies are on this computer, so **Export** a world to keep one elsewhere.
- **New versions**: whether ipg may ask GitHub once a day if there is one, and a button to look
  now. It only tells you; you download it yourself.
- **Logs**: a log of what the app did, with nothing of your story in it, to attach to a bug
  report.

## How these pictures were made

The screenshots and recordings were taken with Playwright attached to a debug build over
WebView2's DevTools port (see "Driving the real app with Playwright" in `CLAUDE.md`), with
`APPDATA` pointed at a scratch folder. The GIFs are frame sequences turned into GIFs by
`tools/docgif` (`go run tools/docgif/main.go -h`), which needs nothing but Go.
