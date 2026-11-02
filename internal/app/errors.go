package app

import (
	"errors"

	"ipg/internal/apperr"
	"ipg/internal/store"
)

// codedStorageErr maps a missing row to ERR_NOT_FOUND and everything else to ERR_STORAGE,
// so the frontend can tell "you deleted this in another window" from a real failure.
//
// A nil error stays a true nil: apperr.Wrap returns a typed nil pointer, which would be a
// non-nil error once converted, so `return codedStorageErr(st.Write(...))` must not reach it.
func codedStorageErr(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, store.ErrNotFound) {
		return apperr.Wrap(apperr.CodeNotFound, err)
	}
	return apperr.Wrap(apperr.CodeStorage, err)
}
