// SPDX-License-Identifier: Apache-2.0

// Package updates checks, once a day, whether a newer Tessaly release exists
// on the user's channel. It reads the public list of releases on GitHub with
// a plain GET: no sign-in, no cookies and nothing about this install. Any
// failure is silent, so an offline machine sees no notice and no error.
package updates

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"golang.org/x/mod/semver"
)

// DefaultURL is Tessaly's repo in the GitHub API. The checker reads its
// /releases list on every channel.
const DefaultURL = "https://api.github.com/repos/Tessaly-dev/tessaly"

// URLEnv moves the API base, for tests. It must be https, or http on
// 127.0.0.1 or localhost.
const URLEnv = "TESSALY_UPDATE_URL"

// NightlyURL lists the nightly pre-releases. Nightly users get this link
// instead of the changelog.
const NightlyURL = "https://github.com/Tessaly-dev/tessaly/releases?q=nightly&expanded=true"

// ChangelogURL is the public changelog. Each release has an anchor named
// after its tag, such as #v0.2.0. The link never comes from the release list.
const ChangelogURL = "https://tessaly.dev/changelog/"

// DefaultEvery is how often the checker looks for a release.
const DefaultEvery = 24 * time.Hour

// Channels Tessaly knows. Beta is the newest minor line, such as 0.3.x.
// Stable is the newest release of the line before it, such as 0.2.x.
// Nightly is the newest build of main, a nightly-DATE-COMMIT pre-release.
const (
	Stable  = "stable"
	Beta    = "beta"
	Nightly = "nightly"
)

// maxBody caps the release list the checker reads.
const maxBody = 4 << 20

// ErrLocked means config.toml turned update checks off, so the UI cannot
// turn them on.
var ErrLocked = errors.New("update checks are turned off in config.toml")

// Settings stores the on and off switch from the UI.
type Settings interface {
	UpdateCheck(ctx context.Context) (bool, error)
	SetUpdateCheck(ctx context.Context, on bool) error
}

// Options sets up a Checker.
type Options struct {
	// Current is this build's version, such as v0.1.0. A build whose version
	// is not semver, such as "dev", never checks.
	Current string
	// Channel is Stable or Beta.
	Channel string
	// Off is true when config.toml says check = false.
	Off bool
	// URL is the GitHub API base for the repo. Empty means DefaultURL.
	URL string
	// Client makes the request. Nil means a client with a 15 second timeout.
	Client *http.Client
	// Settings keeps the UI switch.
	Settings Settings
	// Every is the time between checks. Zero means DefaultEvery.
	Every time.Duration
}

// Status is what the UI shows.
type Status struct {
	// Enabled is true when checks run.
	Enabled bool `json:"enabled"`
	// Locked is true when config.toml turned checks off.
	Locked  bool   `json:"locked"`
	Channel string `json:"channel"`
	Current string `json:"current"`
	// Latest is the newest release on the channel, once a check worked. On
	// nightly it is the short commit of the newest nightly build.
	Latest string `json:"latest"`
	// Available is true when Latest is newer than Current.
	Available bool `json:"available"`
	// ChangelogURL links to Latest in the changelog when Available, or to
	// the nightly releases on nightly.
	ChangelogURL string `json:"changelogUrl"`
}

// Checker looks for new releases in the background.
type Checker struct {
	opts Options
	wake chan struct{}

	mu     sync.Mutex
	latest string
}

// New returns a Checker. Run starts it.
func New(opts Options) *Checker {
	if opts.URL == "" {
		opts.URL = DefaultURL
	}
	if opts.Client == nil {
		opts.Client = &http.Client{Timeout: 15 * time.Second}
	}
	if opts.Every == 0 {
		opts.Every = DefaultEvery
	}
	if opts.Channel == "" {
		opts.Channel = Stable
	}
	return &Checker{opts: opts, wake: make(chan struct{}, 1)}
}

// URLFromEnv returns the release list URL from URLEnv, or DefaultURL.
func URLFromEnv() (string, error) {
	raw := os.Getenv(URLEnv)
	if raw == "" {
		return DefaultURL, nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "", fmt.Errorf("%s %q is not a URL", URLEnv, raw)
	}
	local := u.Hostname() == "127.0.0.1" || u.Hostname() == "localhost"
	allowed := u.Scheme == "https" || (u.Scheme == "http" && local)
	if !allowed {
		return "", fmt.Errorf("%s must use https, or http on 127.0.0.1", URLEnv)
	}
	return raw, nil
}

// Run checks now and then every opts.Every until ctx ends. Turning checks on
// from the UI checks again straight away.
func (c *Checker) Run(ctx context.Context) {
	for {
		// A build without a release version, such as "dev", has nothing to
		// compare, so it never checks.
		if c.enabled(ctx) && semver.IsValid(c.opts.Current) {
			// A failed check keeps the last answer. Offline is normal.
			_ = c.check(ctx)
		}
		select {
		case <-ctx.Done():
			return
		case <-c.wake:
		case <-time.After(c.opts.Every):
		}
	}
}

// Status returns what the UI shows.
func (c *Checker) Status(ctx context.Context) Status {
	s := Status{
		Enabled: c.enabled(ctx),
		Locked:  c.opts.Off,
		Channel: c.opts.Channel,
		Current: c.opts.Current,
	}
	if !s.Enabled {
		return s
	}
	c.mu.Lock()
	s.Latest = c.latest
	c.mu.Unlock()
	if s.Latest == "" {
		return s
	}
	if s.Channel == Nightly {
		// Both are short forms of a commit, so either can be the longer one.
		own := nightlyCommit(s.Current)
		same := own != "" && (strings.HasPrefix(own, s.Latest) || strings.HasPrefix(s.Latest, own))
		s.Available = !same
		if s.Available {
			s.ChangelogURL = NightlyURL
		}
		return s
	}
	if semver.Compare(s.Latest, s.Current) > 0 {
		s.Available = true
		s.ChangelogURL = ChangelogURL + "#" + s.Latest
	}
	return s
}

// SetEnabled saves the UI switch. Turning it on checks again.
func (c *Checker) SetEnabled(ctx context.Context, on bool) error {
	if c.opts.Off && on {
		return ErrLocked
	}
	if err := c.opts.Settings.SetUpdateCheck(ctx, on); err != nil {
		return err
	}
	if on {
		select {
		case c.wake <- struct{}{}:
		default:
		}
	}
	return nil
}

// enabled reports whether checks are on: config.toml allows them and the UI
// switch is on.
func (c *Checker) enabled(ctx context.Context) bool {
	if c.opts.Off {
		return false
	}
	on, err := c.opts.Settings.UpdateCheck(ctx)
	return err == nil && on
}

type release struct {
	TagName string `json:"tag_name"`
	Draft   bool   `json:"draft"`
}

// check asks GitHub for the newest release on the channel and keeps it.
func (c *Checker) check(ctx context.Context) error {
	var latest string
	var err error
	if c.opts.Channel == Nightly {
		latest, err = c.nightly(ctx)
	} else {
		latest, err = c.release(ctx)
	}
	if err != nil || latest == "" {
		return err
	}
	c.mu.Lock()
	c.latest = latest
	c.mu.Unlock()
	return nil
}

// get fetches path under the API base and decodes the JSON reply into v.
func (c *Checker) get(ctx context.Context, path string, v any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.opts.URL+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	// GitHub needs a User-Agent. It names the program, not the version.
	req.Header.Set("User-Agent", "tessaly")
	res, err := c.opts.Client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: %s", path, res.Status)
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, maxBody)).Decode(v); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

// release returns the newest tag on the stable or beta channel.
func (c *Checker) release(ctx context.Context) (string, error) {
	var list []release
	if err := c.get(ctx, "/releases?per_page=100", &list); err != nil {
		return "", err
	}
	tags := make([]string, 0, len(list))
	for _, r := range list {
		if !r.Draft {
			tags = append(tags, r.TagName)
		}
	}
	return Pick(tags, c.opts.Channel), nil
}

// nightlyTagRE matches a nightly release tag such as
// nightly-20261130-abc1234 and captures its short commit.
var nightlyTagRE = regexp.MustCompile(`^nightly-[0-9]{8}-([0-9a-f]{7,40})$`)

// nightly returns the short commit of the newest nightly release. GitHub
// lists releases newest first.
func (c *Checker) nightly(ctx context.Context) (string, error) {
	var list []release
	if err := c.get(ctx, "/releases?per_page=100", &list); err != nil {
		return "", err
	}
	for _, r := range list {
		if m := nightlyTagRE.FindStringSubmatch(r.TagName); m != nil && !r.Draft {
			return m[1], nil
		}
	}
	return "", nil
}

var shortCommitRE = regexp.MustCompile(`^[0-9a-f]{7,40}$`)

// nightlyCommit returns the commit in a nightly version such as
// v0.0.0-nightly.20261128.abc1234, or "" for any other version.
func nightlyCommit(version string) string {
	parts := strings.Split(strings.TrimPrefix(semver.Prerelease(version), "-"), ".")
	if len(parts) != 3 || parts[0] != Nightly || !shortCommitRE.MatchString(parts[2]) {
		return ""
	}
	return parts[2]
}

// Pick returns the newest tag on channel, or "". It only counts plain
// vX.Y.Z tags, so release candidates such as v0.2.0-rc.1 never show. Beta
// is the newest tag. Stable is the newest tag of an older minor line, or the
// newest tag when only one minor line exists.
func Pick(tags []string, channel string) string {
	var beta, stable string
	for _, t := range tags {
		if !isRelease(t) {
			continue
		}
		if beta == "" || semver.Compare(t, beta) > 0 {
			beta = t
		}
	}
	if beta == "" || channel == Beta {
		return beta
	}
	line := semver.MajorMinor(beta)
	for _, t := range tags {
		if !isRelease(t) || semver.MajorMinor(t) == line {
			continue
		}
		if stable == "" || semver.Compare(t, stable) > 0 {
			stable = t
		}
	}
	if stable == "" {
		return beta
	}
	return stable
}

// isRelease reports whether t is a full vX.Y.Z tag with no pre-release or
// build part.
func isRelease(t string) bool {
	return semver.IsValid(t) && semver.Canonical(t) == t && semver.Prerelease(t) == ""
}
