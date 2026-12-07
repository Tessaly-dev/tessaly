// SPDX-License-Identifier: Apache-2.0

// Package forge talks to the code host a repo lives on, such as GitHub.
// Features ask for Tessaly actions, such as opening a change or reading its
// status, and the provider for the repo carries them out. GitHub works
// through the gh CLI, so Tessaly reuses your gh sign-in and never stores or
// sees a token.
package forge

import (
	"context"
	"errors"
	"net/url"
	"strings"
)

// CodeHost hosts a repo and its changes: pull requests on GitHub, merge
// requests on GitLab. dir is always a work tree of the repo.
type CodeHost interface {
	// OpenChange opens a change from branch, which must already be
	// pushed, into base, or into the repo's default branch when base is
	// empty, and returns its https URL. When one is already open for
	// branch, it returns that one's URL.
	OpenChange(ctx context.Context, dir, branch, base, title, body string) (string, error)
	// ChangeStatus returns the state, merge status and CI checks of the
	// change at changeURL.
	ChangeStatus(ctx context.Context, dir, changeURL string) (ChangeStatus, error)
}

// ChangeStatus is what a code host says about one change.
type ChangeStatus struct {
	// State is "open", "merged" or "closed".
	State string `json:"state"`
	// Mergeable is "yes", "conflict" or "unknown".
	Mergeable string `json:"mergeable"`
	// HeadSHA is the commit the checks ran on, or empty.
	HeadSHA string  `json:"headSha,omitempty"`
	Checks  []Check `json:"checks"`
}

// Check is one CI check on a change.
type Check struct {
	Name string `json:"name"`
	// Bucket is "pass", "fail", "pending", "skipping" or "cancel".
	Bucket string `json:"bucket"`
	// Link is the check's https page, or empty.
	Link string `json:"link,omitempty"`
}

// maxChecks caps how many checks one change reports.
const maxChecks = 100

var (
	// ErrNoCLI means the code host's CLI is not installed.
	ErrNoCLI = errors.New("the GitHub CLI (gh) is not installed. Install it and run gh auth login on this machine")
	// ErrUnsupported means Tessaly cannot work with the repo's code host
	// yet.
	ErrUnsupported = errors.New("only GitHub repos are supported for now")
)

// checkURL accepts only an absolute https URL, so the UI can link to it
// without risk of a javascript: or other scheme.
func checkURL(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return "", errors.New("not an https URL")
	}
	return u.String(), nil
}

// withoutGit drops GIT_* variables, which could point a CLI's git calls at
// another repo.
func withoutGit(environ []string) []string {
	out := make([]string, 0, len(environ))
	for _, kv := range environ {
		if !strings.HasPrefix(kv, "GIT_") {
			out = append(out, kv)
		}
	}
	return out
}
