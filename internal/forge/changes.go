// SPDX-License-Identifier: Apache-2.0

package forge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// Changes lists a repo's open changes, so a workspace can start from one.
type Changes interface {
	// OpenChanges lists up to maxChanges open changes, newest first. A
	// non-empty query narrows the list with the code host's own search.
	OpenChanges(ctx context.Context, dir, query string) ([]Change, error)
	// Change returns one open change by number.
	Change(ctx context.Context, dir string, number int) (Change, error)
}

// Change is one open pull request. Its title is untrusted text.
type Change struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
	// URL is the change's https page.
	URL string `json:"url"`
	// HeadBranch is the branch the change is made from, and HeadSHA its
	// tip. For a change from a fork, the branch lives in the fork.
	HeadBranch string `json:"headBranch"`
	HeadSHA    string `json:"headSha"`
	// Fork is true when the change comes from another repository, so its
	// branch cannot be pushed to through origin.
	Fork bool `json:"fork,omitempty"`
}

// maxChanges caps how many changes a list returns.
const maxChanges = 30

// ErrBadChange means a code host returned a change Tessaly cannot use, or
// a number that is not a change number.
var ErrBadChange = errors.New("that is not an open pull request Tessaly can start from")

// ghChange is a pull request as gh prints it.
type ghChange struct {
	Number      int    `json:"number"`
	Title       string `json:"title"`
	URL         string `json:"url"`
	State       string `json:"state"`
	HeadRefName string `json:"headRefName"`
	HeadRefOid  string `json:"headRefOid"`
	Cross       bool   `json:"isCrossRepository"`
}

const changeFields = "--json=number,title,url,state,headRefName,headRefOid,isCrossRepository"

// clean checks what gh returned: an https URL, a full commit hash and a
// branch name that cannot be read as an option.
func (c ghChange) clean() (Change, error) {
	u, err := checkURL(c.URL)
	if err != nil || c.Number < 1 || !shaRE.MatchString(c.HeadRefOid) || !validBranch(c.HeadRefName) {
		return Change{}, ErrBadChange
	}
	if c.State != "" && c.State != "OPEN" {
		return Change{}, fmt.Errorf("%w: pull request #%d is not open", ErrBadChange, c.Number)
	}
	return Change{Number: c.Number, Title: clip(c.Title, maxTitle), URL: u,
		HeadBranch: c.HeadRefName, HeadSHA: c.HeadRefOid, Fork: c.Cross}, nil
}

// validBranch accepts a branch name git would take, as a cheap first
// check. gitx checks it again with git check-ref-format before use.
func validBranch(name string) bool {
	return name != "" && len(name) <= 255 && !strings.HasPrefix(name, "-") &&
		!strings.ContainsAny(name, " ~^:?*[\\\x00\x7f") && !strings.Contains(name, "..")
}

// OpenChanges runs gh pr list for the repo's open pull requests. The query
// goes in as one --search= argument, so it cannot be read as a flag.
func (g GitHub) OpenChanges(ctx context.Context, dir, query string) ([]Change, error) {
	args := []string{"pr", "list", "--state=open", fmt.Sprintf("--limit=%d", maxChanges), changeFields}
	if q := strings.TrimSpace(clip(query, maxQuery)); q != "" {
		args = append(args, "--search="+q)
	}
	out, err := g.run(ctx, dir, "", true, args...)
	if err != nil {
		return nil, err
	}
	var raw []ghChange
	if err := json.Unmarshal([]byte(out), &raw); err != nil {
		return nil, fmt.Errorf("gh pr list: bad output: %w", err)
	}
	list := []Change{}
	for _, r := range raw {
		if len(list) == maxChanges {
			break
		}
		if c, err := r.clean(); err == nil {
			list = append(list, c)
		}
	}
	return list, nil
}

// Change runs gh pr view for one pull request by number.
func (g GitHub) Change(ctx context.Context, dir string, number int) (Change, error) {
	if number < 1 {
		return Change{}, ErrBadChange
	}
	out, err := g.run(ctx, dir, "", true, "pr", "view", changeFields, "--", strconv.Itoa(number))
	if err != nil {
		return Change{}, err
	}
	var raw ghChange
	if err := json.Unmarshal([]byte(out), &raw); err != nil {
		return Change{}, fmt.Errorf("gh pr view: bad output: %w", err)
	}
	return raw.clean()
}

// OpenChanges lists open changes on the repo's code host.
func (a *Auto) OpenChanges(ctx context.Context, dir, query string) ([]Change, error) {
	c, err := a.changesFor(ctx, dir)
	if err != nil {
		return nil, err
	}
	return c.OpenChanges(ctx, dir, query)
}

// Change reads one open change from the repo's code host.
func (a *Auto) Change(ctx context.Context, dir string, number int) (Change, error) {
	c, err := a.changesFor(ctx, dir)
	if err != nil {
		return Change{}, err
	}
	return c.Change(ctx, dir, number)
}

func (a *Auto) changesFor(ctx context.Context, dir string) (Changes, error) {
	h, err := a.For(ctx, dir)
	if err != nil {
		return nil, err
	}
	c, ok := h.(Changes)
	if !ok {
		return nil, fmt.Errorf("%w: this code host has no pull requests Tessaly can list", ErrUnsupported)
	}
	return c, nil
}
