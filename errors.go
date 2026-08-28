package main

import (
	"errors"

	"ipg/internal/apperr"
	"ipg/internal/store"
)

// codedStorageErr maps a missing row to ERR_NOT_FOUND and everything else to ERR_STORAGE,
// so the frontend can tell "you deleted this in another window" from a real failure.
//
// Here rather than on a service, because fourteen of the twenty root files call it and it
// belonged to none of them — it lived at the bottom of campaignservice.go for no reason
// beyond being written there first. Same argument as card.go, which is a whole file for one
// shared conversion: a helper every service reaches for wants a name a reader can guess.
func codedStorageErr(err error) error {
	if errors.Is(err, store.ErrNotFound) {
		return apperr.Wrap(apperr.CodeNotFound, err)
	}
	return apperr.Wrap(apperr.CodeStorage, err)
}
