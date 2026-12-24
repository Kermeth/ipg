// Package apperr carries stable, machine-readable error codes across the Go/JS boundary.
//
// Go never produces user-facing prose: the frontend owns all translation, so adding a
// language needs no backend change. Detail is developer-facing only and must not be shown
// to the player untranslated.
package apperr

import (
	"errors"
	"fmt"
)

// Codes. Every value here needs a matching key in frontend/src/lib/i18n/*.json.
const (
	CodeLLMUnreachable = "ERR_LLM_UNREACHABLE"
	CodeLLMBadStatus   = "ERR_LLM_BAD_STATUS"
	CodeLLMBadResponse = "ERR_LLM_BAD_RESPONSE"
	CodeLLMAborted     = "ERR_LLM_ABORTED"
	// CodeLLMAuth means the endpoint refused the API key (401/403). Split from BAD_STATUS
	// because its remedy is a different field on the same screen.
	CodeLLMAuth = "ERR_LLM_AUTH"
	// CodeNoEmbeddings means the endpoint answered but serves no embeddings model. KoboldCpp
	// reports this as a 200 with an empty vector, so it is detected from the payload.
	CodeNoEmbeddings    = "ERR_NO_EMBEDDINGS"
	CodeInvalidEndpoint = "ERR_INVALID_ENDPOINT"
	CodeStorage         = "ERR_STORAGE"
	CodeNotFound        = "ERR_NOT_FOUND"
	CodeInvalidInput    = "ERR_INVALID_INPUT"
	CodeBusy            = "ERR_BUSY"
	CodeNoModel         = "ERR_NO_MODEL"
	// CodeChooseModel means a hosted server answers and takes the key, but no chat model is
	// chosen: unlike KoboldCpp it has no one loaded model to fall back on.
	CodeChooseModel = "ERR_CHOOSE_MODEL"
	CodeInternal    = "ERR_INTERNAL"
	// CodeImageUnreadable covers anything a portrait cannot be made from: not an image,
	// a format with no decoder, or a file too large to decode safely.
	CodeImageUnreadable = "ERR_IMAGE_UNREADABLE"
	// CodeNothingToRetry means the last thing in the transcript is not a reply that could
	// be written again.
	CodeNothingToRetry = "ERR_NOTHING_TO_RETRY"
	// CodePendingRoll means a beat is waiting on a roll the player has not answered yet.
	//
	// ERR_BUSY's sibling, and separate from it because the two are different states with
	// different remedies: busy means a generation is running and the answer is to wait, this
	// means the app is waiting on the PLAYER and the answer is to roll or withdraw. Telling
	// somebody to wait for themselves is the kind of message that makes an app feel broken.
	CodePendingRoll = "ERR_PENDING_ROLL"
	// CodeNotACard means the file is neither a character card nor an image carrying one.
	// Distinct from ERR_INVALID_INPUT because "that value is not valid" tells someone who
	// picked the wrong file nothing at all.
	CodeNotACard = "ERR_NOT_A_CARD"
	// CodeNotAPreset means the file is not a chat-completion preset.
	CodeNotAPreset = "ERR_NOT_A_PRESET"
	// CodeNotALorebook means the file is not SillyTavern World Info or a character book.
	CodeNotALorebook = "ERR_NOT_A_LOREBOOK"
	// CodeNotAWorld means the file is not a world exported by this app (or one too new).
	CodeNotAWorld = "ERR_NOT_A_WORLD"
	// CodeDownloadFailed means an image a card links to could not be fetched: the site is
	// down or refused, or the link is not one the app will follow (not https, or to this
	// machine or its local network).
	CodeDownloadFailed = "ERR_DOWNLOAD_FAILED"
	// CodeNoVision means the call needs a model that reads images and the server has none
	// (KoboldCpp without a vision projector, a model whose listing declares no image input,
	// or a server that does not say).
	CodeNoVision = "ERR_NO_VISION"
	// CodeDatabaseDamaged means the app's own file is broken; the remedy is a backup.
	CodeDatabaseDamaged = "ERR_DATABASE_DAMAGED"
	// CodeBackupFailed means a copy could not be written, so what needed one was not done.
	CodeBackupFailed = "ERR_BACKUP_FAILED"
	// CodeBackupDamaged means the chosen copy is not whole, so it was not restored.
	CodeBackupDamaged = "ERR_BACKUP_DAMAGED"
	// CodeRestoreFailed means a restore was not done; the stories are as they were.
	CodeRestoreFailed = "ERR_RESTORE_FAILED"
	// CodeUpdateCheck means GitHub did not say which version is the latest.
	CodeUpdateCheck = "ERR_UPDATE_CHECK"
	// CodeFileExists means the name to save under is taken, and the user was not asked about it.
	CodeFileExists = "ERR_FILE_EXISTS"
)

// AllCodes lists every code. Kept in sync by TestCatalogsCoverEveryErrorCode, which fails
// if a code has no translation in the UI catalogs.
func AllCodes() []string {
	return []string{
		CodeDownloadFailed,
		CodeLLMUnreachable,
		CodeLLMBadStatus,
		CodeLLMBadResponse,
		CodeLLMAborted,
		CodeLLMAuth,
		CodeNoEmbeddings,
		CodeInvalidEndpoint,
		CodeStorage,
		CodeNotFound,
		CodeInvalidInput,
		CodeBusy,
		CodeNoModel,
		CodeChooseModel,
		CodeInternal,
		CodeImageUnreadable,
		CodeNothingToRetry,
		CodePendingRoll,
		CodeNotACard,
		CodeNotAPreset,
		CodeNotALorebook,
		CodeNotAWorld,
		CodeNoVision,
	}
}

// Error pairs a stable code with developer-facing detail.
//
// Status is the HTTP status, or the numeric code a provider put in an error body (OpenRouter
// answers 200 with {"error": {"code": 502, ...}} when the model behind it fails); 0 when
// there is none. A number is safe to trace, unlike Detail, which may echo the prompt.
type Error struct {
	Code   string `json:"code"`
	Detail string `json:"detail,omitempty"`
	Status int    `json:"status,omitempty"`
}

func (e *Error) Error() string {
	if e.Detail == "" {
		return e.Code
	}
	return e.Code + ": " + e.Detail
}

// New builds a coded error.
func New(code, format string, args ...any) *Error {
	return &Error{Code: code, Detail: fmt.Sprintf(format, args...)}
}

// Wrap attaches a code to an existing error, passing nil through unchanged.
//
// It returns error, not *Error, so a nil err gives a true nil: a typed nil pointer converted
// to error is non-nil, and `return apperr.Wrap(code, maybeNil)` would report success as a
// failure.
func Wrap(code string, err error) error {
	if err == nil {
		return nil
	}
	return &Error{Code: code, Detail: err.Error()}
}

// StatusOf reports the status err carries, or 0.
func StatusOf(err error) int {
	var e *Error
	if errors.As(err, &e) && e != nil {
		return e.Status
	}
	return 0
}

// DetailOf reports the detail err carries: an *Error's Detail, a plain error's text, or "".
func DetailOf(err error) string {
	if err == nil {
		return ""
	}
	var e *Error
	if errors.As(err, &e) {
		if e == nil {
			return ""
		}
		return e.Detail
	}
	return err.Error()
}

// CodeOf reports the code carried by err, or CodeInternal for a plain error.
func CodeOf(err error) string {
	if err == nil {
		return ""
	}
	if e, ok := err.(*Error); ok {
		return e.Code
	}
	return CodeInternal
}
