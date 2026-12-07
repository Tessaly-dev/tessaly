// SPDX-License-Identifier: Apache-2.0

package forge

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/tessaly-dev/tessaly/internal/gitx"
)

// timeout caps every gh call.
const timeout = time.Minute

// GitHub works with GitHub and GitHub Enterprise through the gh CLI.
type GitHub struct {
	// Bin is the gh program. Empty means "gh" from PATH.
	Bin string
	// Budget caps background calls. Nil means no cap.
	Budget *Budget
}

// OpenChange runs gh pr create. The title and base go in as one --title=
// and --base= argument each and the body on stdin, so none can be read as
// a flag.
func (g GitHub) OpenChange(ctx context.Context, dir, branch, base, title, body string) (string, error) {
	args := []string{"pr", "create", "--head=" + branch, "--title=" + title, "--body-file=-"}
	if base != "" {
		args = append(args, "--base="+base)
	}
	out, err := g.run(ctx, dir, body, true, args...)
	if err != nil && strings.Contains(err.Error(), "already exists") {
		// The branch already has an open pull request, perhaps opened
		// outside Tessaly. Use it.
		out, err = g.run(ctx, dir, "", true, "pr", "view", "--json=url", "--jq=.url", "--", branch)
	}
	if err != nil {
		return "", err
	}
	lines := strings.Split(out, "\n")
	last := strings.TrimSpace(lines[len(lines)-1])
	u, err := checkURL(last)
	if err != nil {
		return "", fmt.Errorf("gh returned %q, not a pull request URL", last)
	}
	return u, nil
}

// rollupItem is one entry of gh's statusCheckRollup: a check run from
// GitHub Actions or an app, or a commit status from an older integration.
type rollupItem struct {
	Typename     string `json:"__typename"`
	Name         string `json:"name"`
	WorkflowName string `json:"workflowName"`
	Status       string `json:"status"`
	Conclusion   string `json:"conclusion"`
	DetailsURL   string `json:"detailsUrl"`
	Context      string `json:"context"`
	State        string `json:"state"`
	TargetURL    string `json:"targetUrl"`
	StartedAt    string `json:"startedAt"`
}

var shaRE = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)

// ChangeStatus runs gh pr view once for the pull request's state, merge
// status and checks.
func (g GitHub) ChangeStatus(ctx context.Context, dir, prURL string) (ChangeStatus, error) {
	if _, err := checkURL(prURL); err != nil {
		return ChangeStatus{}, fmt.Errorf("%q is not a pull request URL", prURL)
	}
	out, err := g.run(ctx, dir, "", false, "pr", "view", "--json=state,mergeable,headRefOid,statusCheckRollup", "--", prURL)
	if err != nil {
		return ChangeStatus{}, err
	}
	var v struct {
		State      string       `json:"state"`
		Mergeable  string       `json:"mergeable"`
		HeadRefOid string       `json:"headRefOid"`
		Rollup     []rollupItem `json:"statusCheckRollup"`
	}
	if err := json.Unmarshal([]byte(out), &v); err != nil {
		return ChangeStatus{}, fmt.Errorf("gh pr view: bad output: %w", err)
	}
	s := ChangeStatus{State: "open", Mergeable: "unknown", Checks: checksFrom(v.Rollup)}
	switch v.State {
	case "MERGED":
		s.State = "merged"
	case "CLOSED":
		s.State = "closed"
	}
	switch v.Mergeable {
	case "MERGEABLE":
		s.Mergeable = "yes"
	case "CONFLICTING":
		s.Mergeable = "conflict"
	}
	if shaRE.MatchString(v.HeadRefOid) {
		s.HeadSHA = v.HeadRefOid
	}
	return s, nil
}

// checksFrom turns the rollup into checks the way gh pr checks does: a
// re-run check shows only its latest run, and buckets follow gh's.
func checksFrom(items []rollupItem) []Check {
	type seen struct {
		at    int
		start string
	}
	byKey := make(map[string]seen)
	list := []Check{}
	for _, it := range items {
		c := Check{Name: it.Name, Link: it.DetailsURL}
		state := it.Conclusion
		if it.Typename == "StatusContext" {
			c.Name, c.Link, state = it.Context, it.TargetURL, it.State
		} else if it.Status != "COMPLETED" {
			state = it.Status
		}
		c.Bucket = bucket(state)
		// Only https links reach the UI.
		if _, err := checkURL(c.Link); err != nil {
			c.Link = ""
		}
		key := it.Typename + "\x00" + it.WorkflowName + "\x00" + c.Name
		if old, ok := byKey[key]; ok {
			if it.StartedAt > old.start {
				list[old.at] = c
				byKey[key] = seen{old.at, it.StartedAt}
			}
			continue
		}
		if len(list) == maxChecks {
			continue
		}
		byKey[key] = seen{len(list), it.StartedAt}
		list = append(list, c)
	}
	return list
}

// bucket maps a GitHub check state or conclusion to a bucket.
func bucket(state string) string {
	switch state {
	case "SUCCESS":
		return "pass"
	case "SKIPPED", "NEUTRAL":
		return "skipping"
	case "ERROR", "FAILURE", "TIMED_OUT", "ACTION_REQUIRED", "STARTUP_FAILURE":
		return "fail"
	case "CANCELLED":
		return "cancel"
	default:
		return "pending"
	}
}

// signedIn reports whether gh has a sign-in for host, such as a GitHub
// Enterprise server.
func (g GitHub) signedIn(ctx context.Context, dir, host string) bool {
	_, err := g.run(ctx, dir, "", true, "auth", "status", "--hostname="+host)
	return err == nil
}

// run runs gh with args in dir, with stdin, and returns trimmed stdout.
// Calls the user asked for pass must, so the budget counts them but never
// refuses them.
func (g GitHub) run(ctx context.Context, dir, stdin string, must bool, args ...string) (string, error) {
	if err := g.Budget.take(must); err != nil {
		return "", err
	}
	bin := g.Bin
	if bin == "" {
		bin = "gh"
	}
	path, err := exec.LookPath(bin)
	if err != nil {
		return "", ErrNoCLI
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, path, args...) // #nosec G204 -- fixed argv, no shell.
	cmd.Dir = dir
	cmd.Env = append(withoutGit(os.Environ()),
		"GH_PROMPT_DISABLED=1",    // Fail instead of asking a question.
		"GH_NO_UPDATE_NOTIFIER=1", // No network call to check for updates.
		"GH_SPINNER_DISABLED=1",   // Plain output.
		"NO_COLOR=1",
		"GIT_TERMINAL_PROMPT=0",
	)
	// A new session has no controlling terminal, so nothing can prompt
	// in tess serve's terminal.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Stdin = strings.NewReader(stdin)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if strings.Contains(strings.ToLower(msg), "rate limit") {
			g.Budget.pause()
		}
		return strings.TrimSpace(stdout.String()), fmt.Errorf("gh %s %s: %s", args[0], args[1], gitx.Redact(msg))
	}
	return strings.TrimSpace(stdout.String()), nil
}

// ghIssue is an issue as gh prints it.
type ghIssue struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
	URL    string `json:"url"`
	Body   string `json:"body"`
}

func (i ghIssue) issue() Issue {
	n := fmt.Sprint(i.Number)
	return Issue{Ref: n, Label: "#" + n, Title: i.Title, URL: i.URL, Body: i.Body}
}

// issueRE is a GitHub issue number.
var issueRE = regexp.MustCompile(`^[1-9][0-9]{0,9}$`)

// Issues runs gh issue list for the repo's open issues. The query goes in
// as one --search= argument, so it cannot be read as a flag.
func (g GitHub) Issues(ctx context.Context, dir, query string) ([]Issue, error) {
	args := []string{"issue", "list", "--state=open", fmt.Sprintf("--limit=%d", maxIssues), "--json=number,title,url"}
	if q := strings.TrimSpace(clip(query, maxQuery)); q != "" {
		args = append(args, "--search="+q)
	}
	out, err := g.run(ctx, dir, "", true, args...)
	if err != nil {
		return nil, err
	}
	var raw []ghIssue
	if err := json.Unmarshal([]byte(out), &raw); err != nil {
		return nil, fmt.Errorf("gh issue list: bad output: %w", err)
	}
	list := []Issue{}
	for _, r := range raw {
		if len(list) == maxIssues {
			break
		}
		if is, err := CleanIssue(r.issue(), false); err == nil {
			list = append(list, is)
		}
	}
	return list, nil
}

// Issue runs gh issue view for one issue by number.
func (g GitHub) Issue(ctx context.Context, dir, ref string) (Issue, error) {
	ref = strings.TrimPrefix(strings.TrimSpace(ref), "#")
	if !issueRE.MatchString(ref) {
		return Issue{}, ErrBadRef
	}
	out, err := g.run(ctx, dir, "", true, "issue", "view", "--json=number,title,url,body", "--", ref)
	if err != nil {
		return Issue{}, err
	}
	var raw ghIssue
	if err := json.Unmarshal([]byte(out), &raw); err != nil {
		return Issue{}, fmt.Errorf("gh issue view: bad output: %w", err)
	}
	return CleanIssue(raw.issue(), true)
}
