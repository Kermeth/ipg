package app

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"ipg/internal/apperr"
)

// writeSaved writes a file where a save dialog said, and returns its path. A name without one
// of exts gets the first. The dialog asked about replacing the name it saw, not that longer
// one, so a file already there is refused rather than overwritten.
func writeSaved(path string, data []byte, exts ...string) (string, error) {
	flags := os.O_WRONLY | os.O_CREATE | os.O_TRUNC
	if !slices.Contains(exts, strings.ToLower(filepath.Ext(path))) {
		path += exts[0]
		flags = os.O_WRONLY | os.O_CREATE | os.O_EXCL
	}
	f, err := os.OpenFile(path, flags, 0o644)
	if errors.Is(err, fs.ErrExist) {
		return "", apperr.Wrap(apperr.CodeFileExists, err)
	}
	if err != nil {
		return "", apperr.Wrap(apperr.CodeStorage, err)
	}
	_, err = f.Write(data)
	if err := errors.Join(err, f.Close()); err != nil {
		return "", apperr.Wrap(apperr.CodeStorage, err)
	}
	return path, nil
}
