# Changelog

Each release's section here becomes its release notes (`.github/workflows/release.yml`).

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
