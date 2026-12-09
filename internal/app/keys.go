package app

import (
	"context"
	"encoding/json"

	"ipg/internal/apperr"
	"ipg/internal/secret"
	"ipg/internal/trace"
)

// API keys are sealed before they are stored (internal/secret: DPAPI for the Windows account,
// the desktop keyring on Linux), in llm.apiKey and in every profile's slot. They are opened
// only to build the client; the screen never gets one back, only how it is kept
// (Settings.KeyStorage). With no keyring a key stays plain text, and the next start seals it.

// openKey opens a stored key. One that does not open here (another account's database, a
// locked or reset keyring) reads as no key, and lost says so, so Settings can ask for it again.
func openKey(stored string) (key string, lost bool) {
	k, err := secret.Open(stored)
	if err != nil {
		return "", true
	}
	return k, false
}

// sealStoredKeys seals keys stored in plain text by a build from before sealing, at startup.
// Then it checkpoints the WAL, so the plain text does not linger in the log; the store runs
// with secure_delete, so the overwritten cells are zeroed in the database file.
func (s *SettingsService) sealStoredKeys(ctx context.Context) error {
	changed := false
	raw, err := s.st.Setting(ctx, keyAPIKey, "")
	if err != nil {
		return apperr.Wrap(apperr.CodeStorage, err)
	}
	if secret.NeedsSealing(raw) {
		sealed, err := secret.Seal(raw)
		if err != nil {
			return apperr.Wrap(apperr.CodeStorage, err)
		}
		if err := s.st.SetSetting(ctx, keyAPIKey, sealed); err != nil {
			return apperr.Wrap(apperr.CodeStorage, err)
		}
		changed = true
	}
	for _, id := range []string{ProfileLocal, ProfileOpenRouter, ProfileCustom} {
		slot, err := s.st.Setting(ctx, keyProfilePrefix+id, "")
		if err != nil {
			return apperr.Wrap(apperr.CodeStorage, err)
		}
		var p storedProfile
		if slot == "" || json.Unmarshal([]byte(slot), &p) != nil || !secret.NeedsSealing(p.APIKey) {
			continue
		}
		if p.APIKey, err = secret.Seal(p.APIKey); err != nil {
			return apperr.Wrap(apperr.CodeStorage, err)
		}
		out, _ := json.Marshal(p)
		if err := s.st.SetSetting(ctx, keyProfilePrefix+id, string(out)); err != nil {
			return apperr.Wrap(apperr.CodeStorage, err)
		}
		changed = true
	}
	if changed {
		if err := s.st.Checkpoint(ctx); err != nil {
			return apperr.Wrap(apperr.CodeStorage, err)
		}
	}
	return nil
}

// traceKeys records how the live key is kept at startup, and why it is plain text when it is
// (no keyring, a dismissed prompt): the first thing to read when a key shows as unencrypted.
// Nothing at all with no key, so a local setup never reaches the keyring for it.
func (s *SettingsService) traceKeys(ctx context.Context) {
	raw, err := s.st.Setting(ctx, keyAPIKey, "")
	if err != nil || raw == "" {
		return
	}
	scheme := secret.Scheme(raw)
	why := ""
	if scheme == secret.SchemePlain {
		why = secret.Unavailable()
	}
	trace.Event(trace.OpKeys,
		trace.OneOf("store", scheme, secret.SchemeDPAPI, secret.SchemeKeyring, secret.SchemePlain),
		trace.OneOf("why", why, secret.Reasons...))
}
