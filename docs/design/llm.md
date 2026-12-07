# The model server and its connection

Design rules moved out of the root `CLAUDE.md`, which keeps one line for each and
points here. `<config>` is the app's config folder (`%APPDATA%\ipg` on Windows,
`~/.config/ipg` on Linux). Plans under `~/.claude/plans/` live on the Windows machine only.

- **A provider's failure keeps its status and message** (`llm/providererr.go`). OpenRouter
  answers **200** with `{"error": {"code": 502, "message", "metadata": {provider_name, raw}}}`
  and no choices when the model behind it fails, sends the same object in a stream frame, and
  may end a stream with `finish_reason: "error"`; `providerError` turns each into BAD_STATUS
  with `apperr.Error.Status` (also set from HTTP errors) and a clipped detail. The trace gets
  the number (`status`) only. The screen shows the detail on request (`ErrorDetail.svelte`):
  failed Activity entries keep it (`ActivityEntry.ErrorDetail`, memory only), and `codeOf`
  keeps the last ERR_LLM_ error from any screen (`lasterror.svelte.ts`), shown at the top of
  the Activity tab and under the chat's error.
- **Structured model output is untrusted text**, whatever grammar or `response_format` was sent.
  GBNF failures on KoboldCpp are silent: an unparseable grammar is dropped and generation runs
  unconstrained. Parse tolerantly. `llm.CloseJSON` recovers truncated JSON.
- **The API key is write-only from the UI.** `GetSettings` returns `hasApiKey`, never the key,
  and a blank field on save keeps the stored one. **It is sealed before it is stored**
  (`internal/secret`: DPAPI for the Windows account, with app entropy, prefixed `dpapi:v1:`),
  in `llm.apiKey` and in every profile slot (`app/keys.go`: `openKey`, `secret.Seal` in
  `useConfig`). Startup reseals plain keys from older builds and checkpoints the WAL; the
  store runs with `secure_delete = FAST`, so the plain text does not linger in the file. A key
  that does not open (a database from another account) reads as none and
  `Settings.KeyLost` asks for it again. Never log, capture or export a key.
- **Connection profiles are a quick switch** (`app/profiles.go`): `local`, `openrouter`
  (address fixed) and `custom`, each with its own address, key and models in
  `llm.profile.<id>`. The `llm.*` keys stay the live connection that everything reads;
  `SaveConnection` writes both, `SwitchProfile` copies a slot back (an empty custom one
  leaves no client, as a bad address at startup does). A connection saved before profiles
  belongs to the profile its host names (`profileOf`). Settings and the header chip both
  switch (`connection.svelte.ts`).
- **Reasoning is never story.** `<think>`-style blocks (and `reasoning_content` deltas) are split
  off while streaming (`prompt.ThinkFilter`, `SplitThink`), stored in `messages.reasoning`,
  shown collapsed, and never sent back to the model.
