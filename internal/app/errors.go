package app

import (
	"context"
	"errors"

	"ipg/internal/apperr"
	"ipg/internal/store"
)

// codedStorageErr maps a missing row to ERR_NOT_FOUND and everything else to ERR_STORAGE,
// so the frontend can tell "you deleted this in another window" from a real failure. A read cut
// short by Stop is a cancelled request, not a storage failure. An error that has a code already
// keeps it, so a transaction may hand back either kind.
//
// A nil error stays a true nil: apperr.Wrap returns a typed nil pointer, which would be a
// non-nil error once converted, so `return codedStorageErr(st.Write(...))` must not reach it.
func codedStorageErr(err error) error {
	if err == nil {
		return nil
	}
	var coded *apperr.Error
	if errors.As(err, &coded) {
		return err
	}
	if errors.Is(err, store.ErrNotFound) {
		return apperr.Wrap(apperr.CodeNotFound, err)
	}
	if errors.Is(err, context.Canceled) {
		return apperr.Wrap(apperr.CodeLLMAborted, err)
	}
	return apperr.Wrap(apperr.CodeStorage, err)
}
