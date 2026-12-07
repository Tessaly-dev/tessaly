// SPDX-License-Identifier: Apache-2.0

package forge

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/tessaly-dev/tessaly/internal/gitx"
)

// remote is the git remote whose host picks the provider. It matches the
// remote workspaces push to.
const remote = "origin"

// recheckNo is how long Auto remembers that gh has no sign-in for a host,
// so a gh auth login takes effect without a restart.
const recheckNo = 5 * time.Minute

// Auto is the CodeHost for every repo. It picks the provider from the host
// of the repo's origin remote, so callers need not know where a repo lives.
type Auto struct {
	GitHub GitHub

	mu sync.Mutex
	// hosts remembers whether gh has a sign-in for a host that is not
	// github.com. A "no" expires at its time.
	hosts map[string]hostAnswer
	now   func() time.Time
}

type hostAnswer struct {
	github bool
	until  time.Time
}

// OpenChange opens a change on the repo's code host.
func (a *Auto) OpenChange(ctx context.Context, dir, branch, base, title, body string) (string, error) {
	h, err := a.For(ctx, dir)
	if err != nil {
		return "", err
	}
	return h.OpenChange(ctx, dir, branch, base, title, body)
}

// ChangeStatus reads a change's status from the repo's code host.
func (a *Auto) ChangeStatus(ctx context.Context, dir, changeURL string) (ChangeStatus, error) {
	h, err := a.For(ctx, dir)
	if err != nil {
		return ChangeStatus{}, err
	}
	return h.ChangeStatus(ctx, dir, changeURL)
}

// Issues lists open issues from the repo's tracker.
func (a *Auto) Issues(ctx context.Context, dir, query string) ([]Issue, error) {
	t, err := a.TrackerFor(ctx, dir)
	if err != nil {
		return nil, err
	}
	return t.Issues(ctx, dir, query)
}

// Issue reads one issue from the repo's tracker.
func (a *Auto) Issue(ctx context.Context, dir, ref string) (Issue, error) {
	t, err := a.TrackerFor(ctx, dir)
	if err != nil {
		return Issue{}, err
	}
	return t.Issue(ctx, dir, ref)
}

// TrackerFor returns the issue tracker of the repo at dir. Today that is
// the code host's own, when it has one.
func (a *Auto) TrackerFor(ctx context.Context, dir string) (Tracker, error) {
	h, err := a.For(ctx, dir)
	if err != nil {
		return nil, err
	}
	t, ok := h.(Tracker)
	if !ok {
		return nil, fmt.Errorf("%w: this code host has no issues Tessaly can read", ErrUnsupported)
	}
	return t, nil
}

// For returns the provider for the repo at dir, or an error that wraps
// ErrUnsupported and says why.
func (a *Auto) For(ctx context.Context, dir string) (CodeHost, error) {
	raw, err := gitx.RemoteURL(ctx, dir, remote)
	if err != nil {
		return nil, fmt.Errorf("%w: this repo has no %s remote", ErrUnsupported, remote)
	}
	host := RemoteHost(raw)
	switch {
	case host == "":
		return nil, fmt.Errorf("%w: this repo's %s remote is not on a code host", ErrUnsupported, remote)
	case host == "github.com" || strings.HasSuffix(host, ".ghe.com"):
		return a.GitHub, nil
	case a.ghSignedIn(ctx, dir, host):
		// GitHub Enterprise Server on its own domain.
		return a.GitHub, nil
	}
	return nil, fmt.Errorf("%w: this repo's %s remote is on %s", ErrUnsupported, remote, host)
}

// ghSignedIn asks gh once whether it has a sign-in for host.
func (a *Auto) ghSignedIn(ctx context.Context, dir, host string) bool {
	a.mu.Lock()
	if a.now == nil {
		a.now = time.Now
	}
	ans, ok := a.hosts[host]
	now := a.now()
	a.mu.Unlock()
	if ok && (ans.github || now.Before(ans.until)) {
		return ans.github
	}
	yes := a.GitHub.signedIn(ctx, dir, host)
	a.mu.Lock()
	if a.hosts == nil {
		a.hosts = make(map[string]hostAnswer)
	}
	a.hosts[host] = hostAnswer{github: yes, until: now.Add(recheckNo)}
	a.mu.Unlock()
	return yes
}

// hostRE is a plain lower-case DNS name, so a host never reaches gh as a
// flag or with odd characters.
var hostRE = regexp.MustCompile(`^[a-z0-9]([a-z0-9.-]*[a-z0-9])?$`)

// RemoteHost returns the lower-case host of a git remote URL, such as
// "github.com" for https://github.com/a/b.git or git@github.com:a/b.git. A
// local path, a file:// URL or anything odd returns "".
func RemoteHost(raw string) string {
	var host string
	if strings.Contains(raw, "://") {
		u, err := url.Parse(raw)
		if err != nil || u.Scheme == "file" {
			return ""
		}
		host = u.Hostname()
	} else if i := strings.Index(raw, ":"); i > 0 && !strings.ContainsAny(raw[:i], `/\`) {
		// scp style: [user@]host:path
		host = raw[:i]
		if j := strings.LastIndex(host, "@"); j >= 0 {
			host = host[j+1:]
		}
	}
	host = strings.ToLower(host)
	if !hostRE.MatchString(host) {
		return ""
	}
	return host
}
