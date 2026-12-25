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
  (`internal/secret`), in `llm.apiKey` and in every profile slot (`app/keys.go`: `openKey`,
  `secret.Seal` in `useConfig`):
  - **Windows:** DPAPI for the Windows account, with app entropy, prefixed `dpapi:v1:`.
  - **Linux:** AES-256-GCM under a random 32-byte key kept in the desktop keyring (the
    freedesktop Secret Service over D-Bus: GNOME Keyring, oo7, KWallet), app entropy as
    additional data, prefixed `keyring:v1:`; the scheme Chrome uses on Linux. The key is one
    item (`application=ipg`, `purpose=api-key-seal`) in the default collection, never the
    session one (forgotten at logout). It is read once a run and kept in memory; a failure
    (no keyring, dismissed unlock prompt, no answer in `callTimeout` / `promptTimeout`) is
    remembered for the run, so the prompt does not come back. Opening never makes a key.
  - **Neither** (no keyring, another OS): the key stays plain text. `Settings.KeyStorage`
    (`dpapi` / `keyring` / `plain`) tells the screen how it is kept, and the startup trace line
    `secret.keys` records it with the reason when plain.

  Startup reseals plain keys (from older builds, or a run with no keyring) and checkpoints the
  WAL; the store runs with `secure_delete = FAST`, so the plain text does not linger in the
  file. A key that does not open (another account's or OS's database, a locked or reset
  keyring) reads as none and `Settings.KeyLost` asks for it again; the stored value is left as
  it is until a new key is saved, so it opens again once the keyring is back. Tests seal with
  a key in memory (`secret.UseMemoryKeyring`, `internal/app`'s `TestMain`); never let a test
  reach the real keyring. Never log, capture or export a key.
- **Connection profiles are a quick switch** (`app/profiles.go`): `local`, `openrouter`
  (address fixed) and `custom`, each with its own address, key and models in
  `llm.profile.<id>`. The `llm.*` keys stay the live connection that everything reads;
  `SaveConnection` writes both, `SwitchProfile` copies a slot back (an empty custom one
  leaves no client, as a bad address at startup does). A connection saved before profiles
  belongs to the profile its host names (`profileOf`). Settings and the header chip both
  switch (`connection.svelte.ts`).
- **"Connected" means a reply could be written.** OpenRouter lists its models to anyone, so
  `Probe` also asks `/v1/key` there, and only a refused key fails it. With no chat model chosen
  the status is `ERR_CHOOSE_MODEL` (`needsModel`): still not connected, but with the model list
  for the picker. It only reports; generation is not refused for it. `ConnectCard.svelte`, on the
  world list and the Begin panel, shows while the status is not connected. While it shows, off
  OpenRouter, it asks `SettingsService.Answering` every 3 s: a bare connection, untraced. Only a yes
  runs the full probe, so a model that finishes loading is noticed with no click and nothing else
  ever polls. It suggests the models in `frontend/src/lib/models.ts` (direct GGUF links by
  graphics memory; check the links when changing them). **Begin the story is disabled while the
  status says nothing answers**, but not for `ERR_CHOOSE_MODEL`.
- **Reasoning is never story.** `<think>`-style blocks (and `reasoning_content` deltas) are split
  off while streaming (`prompt.ThinkFilter`, `SplitThink`), stored in `messages.reasoning`,
  shown collapsed, and never sent back to the model.
