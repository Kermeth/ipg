package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"ipg/internal/apperr"
	"ipg/internal/buildinfo"
)

// Whether a newer version is out, asked of GitHub at most once a day and only once the user
// has said yes: nothing leaves this computer without it. The app never downloads anything;
// the screen opens the releases page.
const (
	releaseAPI  = "https://api.github.com/repos/Kermeth/ipg/releases/latest"
	releasePage = "https://github.com/Kermeth/ipg/releases/latest"
	updateEvery = 24 * time.Hour

	keyUpdateCheck  = "update.check" // "" (not asked yet), "on" or "off"
	keyUpdateAt     = "update.at"
	keyUpdateLatest = "update.latest"
)

// UpdateStatus is what the screens show about new versions.
type UpdateStatus struct {
	// Check is "on", "off", or "" while the user has not been asked.
	Check   string `json:"check"`
	Current string `json:"current"`
	// Newer is the version out there when it is newer than this one, "" otherwise.
	Newer string `json:"newer"`
	Page  string `json:"page"`
}

// Updates reports what is known about new versions, without asking anyone: a screen shows it
// at once, and then calls DailyUpdateCheck.
func (s *SettingsService) Updates(ctx context.Context) (UpdateStatus, error) {
	return s.updateStatus(ctx)
}

// DailyUpdateCheck asks GitHub when the check is on and a day has passed since it last asked,
// whether or not it got an answer. A failure is not worth a word: the last answer stands.
func (s *SettingsService) DailyUpdateCheck(ctx context.Context) (UpdateStatus, error) {
	st, err := s.updateStatus(ctx)
	if err != nil || st.Check != "on" {
		return st, err
	}
	raw, err := s.st.Setting(ctx, keyUpdateAt, "0")
	if err != nil {
		return UpdateStatus{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	at, _ := strconv.ParseInt(raw, 10, 64)
	// A last check in the future is a clock that was wrong.
	if since := time.Since(time.Unix(at, 0)); since >= 0 && since < updateEvery {
		return st, nil
	}
	if s.askRelease(ctx) != nil {
		return st, nil
	}
	return s.updateStatus(ctx)
}

// CheckUpdates asks GitHub now, whatever the setting: the user pressed the button.
func (s *SettingsService) CheckUpdates(ctx context.Context) (UpdateStatus, error) {
	if err := s.askRelease(ctx); err != nil {
		return UpdateStatus{}, apperr.Wrap(apperr.CodeUpdateCheck, err)
	}
	return s.updateStatus(ctx)
}

// SetUpdateCheck turns the daily check on or off. It asks nothing itself.
func (s *SettingsService) SetUpdateCheck(ctx context.Context, on bool) (UpdateStatus, error) {
	v := "off"
	if on {
		v = "on"
	}
	if err := s.st.SetSetting(ctx, keyUpdateCheck, v); err != nil {
		return UpdateStatus{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	return s.updateStatus(ctx)
}

func (s *SettingsService) updateStatus(ctx context.Context) (UpdateStatus, error) {
	out := UpdateStatus{Current: buildinfo.Version, Page: releasePage}
	var err error
	if out.Check, err = s.st.Setting(ctx, keyUpdateCheck, ""); err != nil {
		return UpdateStatus{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	latest, err := s.st.Setting(ctx, keyUpdateLatest, "")
	if err != nil {
		return UpdateStatus{}, apperr.Wrap(apperr.CodeStorage, err)
	}
	if newerVersion(latest, buildinfo.Version) {
		out.Newer = latest
	}
	return out, nil
}

// askRelease asks GitHub for the latest release and keeps the answer. The time is kept first,
// so a failure counts as the day's check too.
func (s *SettingsService) askRelease(ctx context.Context) error {
	if err := s.st.SetSetting(ctx, keyUpdateAt, strconv.FormatInt(time.Now().Unix(), 10)); err != nil {
		return err
	}
	ask := s.latestRelease
	if ask == nil {
		ask = fetchLatestRelease
	}
	v, err := ask(ctx)
	if err != nil {
		return err
	}
	return s.st.SetSetting(ctx, keyUpdateLatest, v)
}

var versionTag = regexp.MustCompile(`^v?(\d{1,5})\.(\d{1,5})\.(\d{1,5})$`)

// newerVersion compares by number. Anything that is not a plain version is never newer.
func newerVersion(a, b string) bool {
	x, y := versionTag.FindStringSubmatch(a), versionTag.FindStringSubmatch(b)
	if x == nil || y == nil {
		return false
	}
	for i := 1; i <= 3; i++ {
		m, _ := strconv.Atoi(x[i])
		n, _ := strconv.Atoi(y[i])
		if m != n {
			return m > n
		}
	}
	return false
}

// fetchLatestRelease reads the version of the latest published release. Only a plain version
// is taken from the answer, never a link or text to show.
func fetchLatestRelease(ctx context.Context) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, releaseAPI, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "ipg")
	req.Header.Set("Accept", "application/vnd.github+json")
	res, err := publicClient.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("status %d", res.StatusCode)
	}
	return parseRelease(res.Body)
}

func parseRelease(r io.Reader) (string, error) {
	var body struct {
		Tag string `json:"tag_name"`
	}
	if err := json.NewDecoder(io.LimitReader(r, 1<<20)).Decode(&body); err != nil {
		return "", err
	}
	if !versionTag.MatchString(body.Tag) {
		return "", fmt.Errorf("not a version")
	}
	return strings.TrimPrefix(body.Tag, "v"), nil
}
