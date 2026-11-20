package llm

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"ipg/internal/apperr"
)

// maxErrorText caps the text kept from a provider's error, so a raw upstream body cannot
// fill the screen.
const maxErrorText = 600

// providerBody is the error object OpenAI-style servers put in a body. OpenRouter sends it
// with a 200, in place of choices, when the model behind it fails mid-request, and in a
// stream frame; its code is a number (an HTTP status), OpenAI's is a word.
type providerBody struct {
	Error *struct {
		Code     json.RawMessage `json:"code"`
		Message  string          `json:"message"`
		Type     string          `json:"type"`
		Metadata struct {
			ProviderName string          `json:"provider_name"`
			Raw          json.RawMessage `json:"raw"`
			Reasons      []string        `json:"reasons"`
			FlaggedInput string          `json:"flagged_input"`
		} `json:"metadata"`
	} `json:"error"`
}

// providerError reads an error object out of a body, or returns nil when there is none.
// The result is BAD_STATUS (AUTH for 401/403) carrying the provider's numeric code as
// Status, and its message, provider name and upstream reason as Detail.
func providerError(body []byte) *apperr.Error {
	var b providerBody
	if json.Unmarshal(body, &b) != nil || b.Error == nil {
		return nil
	}
	e := b.Error
	status, word := 0, ""
	if raw := strings.TrimSpace(string(e.Code)); raw != "" && raw != "null" {
		if n, err := strconv.Atoi(strings.Trim(raw, `"`)); err == nil {
			status = n
		} else {
			word = strings.Trim(raw, `"`)
		}
	}
	parts := []string{}
	head := "provider error"
	if status != 0 {
		head += fmt.Sprintf(" %d", status)
		if t := http.StatusText(status); t != "" {
			head += " " + t
		}
	}
	if word != "" {
		head += " (" + word + ")"
	} else if e.Type != "" {
		head += " (" + e.Type + ")"
	}
	if p := e.Metadata.ProviderName; p != "" {
		head += " from " + p
	}
	parts = append(parts, head)
	if m := strings.TrimSpace(e.Message); m != "" {
		parts = append(parts, m)
	}
	if len(e.Metadata.Reasons) > 0 {
		parts = append(parts, "flagged: "+strings.Join(e.Metadata.Reasons, ", "))
	}
	if raw := rawText(e.Metadata.Raw); raw != "" && !strings.Contains(e.Message, raw) {
		parts = append(parts, raw)
	}
	code := apperr.CodeLLMBadStatus
	if status == http.StatusUnauthorized || status == http.StatusForbidden && len(e.Metadata.Reasons) == 0 {
		code = apperr.CodeLLMAuth
	}
	return &apperr.Error{Code: code, Detail: clip(strings.Join(parts, ": ")), Status: status}
}

// rawText is the upstream body OpenRouter passes on: a JSON string, or any other JSON as
// written.
func rawText(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return strings.TrimSpace(s)
	}
	return strings.TrimSpace(string(raw))
}

// clip shortens text to maxErrorText, on a rune boundary.
func clip(s string) string {
	s = strings.TrimSpace(s)
	if len(s) <= maxErrorText {
		return s
	}
	cut := maxErrorText
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "…"
}
