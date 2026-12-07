// SPDX-License-Identifier: Apache-2.0

package forge

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeGH writes a stand-in gh that saves its arguments and stdin next to
// itself and then runs script.
func fakeGH(t *testing.T, script string) (bin, dir string) {
	t.Helper()
	dir = t.TempDir()
	bin = filepath.Join(dir, "gh")
	body := "#!/bin/sh\n" +
		"printf '%s\\n' \"$@\" >> \"" + dir + "/args\"\n" +
		"cat > \"" + dir + "/stdin\"\n" +
		"env > \"" + dir + "/env\"\n" +
		script + "\n"
	if err := os.WriteFile(bin, []byte(body), 0o700); err != nil { // #nosec G306 -- the test program must run.
		t.Fatal(err)
	}
	return bin, dir
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path) // #nosec G304 -- test file.
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestOpenPR(t *testing.T) {
	bin, dir := fakeGH(t, `echo "Creating pull request" >&2; echo https://github.com/acme/app/pull/7`)
	t.Setenv("GIT_DIR", "/elsewhere")

	url, err := GitHub{Bin: bin}.OpenChange(context.Background(), t.TempDir(), "tess/fix", "", "--draft; rm -rf ~", "Body\n--web")
	if err != nil {
		t.Fatal(err)
	}
	if url != "https://github.com/acme/app/pull/7" {
		t.Errorf("url = %q", url)
	}
	wantArgs := "pr\ncreate\n--head=tess/fix\n--title=--draft; rm -rf ~\n--body-file=-\n"
	if got := read(t, filepath.Join(dir, "args")); got != wantArgs {
		t.Errorf("args = %q, want %q", got, wantArgs)
	}
	if got := read(t, filepath.Join(dir, "stdin")); got != "Body\n--web" {
		t.Errorf("stdin = %q", got)
	}
	env := read(t, filepath.Join(dir, "env"))
	if !strings.Contains(env, "GH_PROMPT_DISABLED=1") || strings.Contains(env, "GIT_DIR=") {
		t.Errorf("env not cleaned:\n%s", env)
	}
}

func TestOpenPRIntoBase(t *testing.T) {
	bin, dir := fakeGH(t, `echo https://github.com/acme/app/pull/8`)
	if _, err := (GitHub{Bin: bin}).OpenChange(context.Background(), t.TempDir(), "tess/fix", "--web", "t", ""); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(dir, "args")); !strings.HasSuffix(got, "--body-file=-\n--base=--web\n") {
		t.Errorf("args = %q", got)
	}
}

func TestOpenPRUsesExistingPR(t *testing.T) {
	bin, dir := fakeGH(t, `if [ "$2" = create ]; then
  echo 'a pull request for branch "tess/fix" into branch "main" already exists:' >&2
  echo https://github.com/acme/app/pull/3 >&2
  exit 1
fi
echo https://github.com/acme/app/pull/3`)
	url, err := GitHub{Bin: bin}.OpenChange(context.Background(), t.TempDir(), "tess/fix", "", "t", "")
	if err != nil || url != "https://github.com/acme/app/pull/3" {
		t.Fatalf("OpenChange = %q, %v", url, err)
	}
	if args := read(t, filepath.Join(dir, "args")); !strings.HasSuffix(args, "pr\nview\n--json=url\n--jq=.url\n--\ntess/fix\n") {
		t.Errorf("args = %q", args)
	}
}

func TestOpenPRErrors(t *testing.T) {
	ctx := context.Background()
	if _, err := (GitHub{Bin: filepath.Join(t.TempDir(), "no-gh")}).OpenChange(ctx, t.TempDir(), "b", "", "t", ""); !errors.Is(err, ErrNoCLI) {
		t.Errorf("missing gh: err = %v, want ErrNoCLI", err)
	}

	bin, _ := fakeGH(t, `echo "fatal: https://me:ghp_secret@github.com/a/b denied" >&2; exit 1`)
	_, err := GitHub{Bin: bin}.OpenChange(ctx, t.TempDir(), "b", "", "t", "")
	if err == nil || strings.Contains(err.Error(), "ghp_secret") || !strings.Contains(err.Error(), "denied") {
		t.Errorf("failing gh: err = %v, want the redacted message", err)
	}

	for _, out := range []string{"javascript:alert(1)", "http://github.com/a/b/pull/1", "https://u:p@github.com/x", "not a url"} {
		bin, _ := fakeGH(t, "echo '"+out+"'")
		if url, err := (GitHub{Bin: bin}).OpenChange(ctx, t.TempDir(), "b", "", "t", ""); err == nil {
			t.Errorf("gh printed %q: url = %q, want an error", out, url)
		}
	}
}

func TestChangeStatus(t *testing.T) {
	ctx := context.Background()
	pr := "https://github.com/acme/app/pull/7"
	out := `{"state":"OPEN","mergeable":"CONFLICTING","headRefOid":"0123456789abcdef0123456789abcdef01234567","statusCheckRollup":[` +
		`{"__typename":"CheckRun","name":"Go tests","workflowName":"CI","status":"COMPLETED","conclusion":"FAILURE","startedAt":"2026-11-29T10:00:00Z","detailsUrl":"https://github.com/acme/app/actions/runs/1"},` +
		`{"__typename":"CheckRun","name":"E2E","workflowName":"CI","status":"IN_PROGRESS","conclusion":"","detailsUrl":"javascript:alert(1)"},` +
		`{"__typename":"CheckRun","name":"Go tests","workflowName":"CI","status":"COMPLETED","conclusion":"SUCCESS","startedAt":"2026-11-29T10:05:00Z","detailsUrl":"https://github.com/acme/app/actions/runs/2"},` +
		`{"__typename":"CheckRun","name":"Lint","workflowName":"CI","status":"COMPLETED","conclusion":"NEUTRAL"},` +
		`{"__typename":"CheckRun","name":"Old","workflowName":"CI","status":"COMPLETED","conclusion":"CANCELLED"},` +
		`{"__typename":"StatusContext","context":"ci/legacy","state":"ERROR","targetUrl":"https://ci.example.com/1"},` +
		`{"__typename":"StatusContext","context":"ci/wait","state":"EXPECTED"}]}`
	bin, dir := fakeGH(t, "echo '"+out+"'")
	got, err := GitHub{Bin: bin}.ChangeStatus(ctx, t.TempDir(), pr)
	if err != nil {
		t.Fatal(err)
	}
	want := ChangeStatus{State: "open", Mergeable: "conflict", HeadSHA: "0123456789abcdef0123456789abcdef01234567", Checks: []Check{
		// The re-run replaces the first, failed run of the same check.
		{Name: "Go tests", Bucket: "pass", Link: "https://github.com/acme/app/actions/runs/2"},
		{Name: "E2E", Bucket: "pending"},
		{Name: "Lint", Bucket: "skipping"},
		{Name: "Old", Bucket: "cancel"},
		{Name: "ci/legacy", Bucket: "fail", Link: "https://ci.example.com/1"},
		{Name: "ci/wait", Bucket: "pending"},
	}}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("ChangeStatus =\n%+v\nwant\n%+v", got, want)
	}
	if args := read(t, filepath.Join(dir, "args")); args != "pr\nview\n--json=state,mergeable,headRefOid,statusCheckRollup\n--\n"+pr+"\n" {
		t.Errorf("args = %q", args)
	}

	for _, tt := range []struct{ out, state, mergeable string }{
		{`{"state":"MERGED","mergeable":"UNKNOWN","headRefOid":"--flag"}`, "merged", "unknown"},
		{`{"state":"CLOSED","mergeable":"MERGEABLE"}`, "closed", "yes"},
		{`{"state":"WEIRD","mergeable":"WEIRD"}`, "open", "unknown"},
	} {
		bin, _ := fakeGH(t, "echo '"+tt.out+"'")
		got, err := GitHub{Bin: bin}.ChangeStatus(ctx, t.TempDir(), pr)
		if err != nil || got.State != tt.state || got.Mergeable != tt.mergeable || got.HeadSHA != "" || got.Checks == nil {
			t.Errorf("%s: ChangeStatus = %+v, %v", tt.out, got, err)
		}
	}

	bin, _ = fakeGH(t, `echo "authentication required" >&2; exit 4`)
	if _, err := (GitHub{Bin: bin}).ChangeStatus(ctx, t.TempDir(), pr); err == nil {
		t.Error("failing gh: want an error")
	}
	bin, _ = fakeGH(t, `echo 'not json'`)
	if _, err := (GitHub{Bin: bin}).ChangeStatus(ctx, t.TempDir(), pr); err == nil {
		t.Error("bad output: want an error")
	}
	if _, err := (GitHub{Bin: bin}).ChangeStatus(ctx, t.TempDir(), "--web"); err == nil {
		t.Error("flag as URL: want an error")
	}
}

func TestChecksAreCapped(t *testing.T) {
	items := make([]rollupItem, maxChecks+10)
	for i := range items {
		items[i] = rollupItem{Typename: "CheckRun", Name: fmt.Sprint("c", i), Status: "COMPLETED", Conclusion: "SUCCESS"}
	}
	if got := checksFrom(items); len(got) != maxChecks {
		t.Errorf("len = %d, want %d", len(got), maxChecks)
	}
}

func TestRemoteHost(t *testing.T) {
	for raw, want := range map[string]string{
		"https://github.com/acme/app.git":            "github.com",
		"https://user:tok@GitHub.com/acme/app":       "github.com",
		"ssh://git@github.example.com:2222/acme/app": "github.example.com",
		"git@github.com:acme/app.git":                "github.com",
		"github.com:acme/app.git":                    "github.com",
		"gitlab.com:acme/app":                        "gitlab.com",
		"/srv/git/app.git":                           "",
		"./app.git":                                  "",
		"file:///srv/git/app.git":                    "",
		"https://-flag/acme/app":                     "",
		"git@exa_mple.com:acme/app":                  "",
		"":                                           "",
	} {
		if got := RemoteHost(raw); got != want {
			t.Errorf("RemoteHost(%q) = %q, want %q", raw, got, want)
		}
	}
}

// repoWithOrigin makes a git repo whose origin is url.
func repoWithOrigin(t *testing.T, url string) string {
	t.Helper()
	dir := t.TempDir()
	for _, args := range [][]string{{"init", "-q"}, {"remote", "add", "origin", url}} {
		if url == "" && args[0] == "remote" {
			continue
		}
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	return dir
}

func TestAutoPicksTheProvider(t *testing.T) {
	ctx := context.Background()
	// gh has a sign-in only for ghe.example.com.
	bin, dir := fakeGH(t, `if [ "$1" = auth ]; then [ "$3" = --hostname=ghe.example.com ]; exit $?; fi; echo https://x.example.com/pull/1`)
	a := &Auto{GitHub: GitHub{Bin: bin}}

	for _, url := range []string{"https://github.com/acme/app.git", "https://ghe.example.com/acme/app.git", "git@acme.ghe.com:acme/app.git"} {
		if h, err := a.For(ctx, repoWithOrigin(t, url)); err != nil || h == nil {
			t.Errorf("%s: For = %v, %v; want GitHub", url, h, err)
		}
	}
	for _, url := range []string{"https://gitlab.com/acme/app.git", "/srv/git/app.git", ""} {
		repo := repoWithOrigin(t, url)
		if _, err := a.For(ctx, repo); !errors.Is(err, ErrUnsupported) {
			t.Errorf("%q: For err = %v, want ErrUnsupported", url, err)
		}
		if _, err := a.OpenChange(ctx, repo, "b", "", "t", ""); !errors.Is(err, ErrUnsupported) {
			t.Errorf("%q: OpenChange err = %v, want ErrUnsupported", url, err)
		}
	}

	// gh is asked about a host once, and asked again after recheckNo.
	before := strings.Count(read(t, filepath.Join(dir, "args")), "auth\n")
	now := time.Now()
	a.now = func() time.Time { return now }
	gitlab := repoWithOrigin(t, "https://gitlab.com/acme/app.git")
	_, _ = a.For(ctx, gitlab)
	if n := strings.Count(read(t, filepath.Join(dir, "args")), "auth\n"); n != before {
		t.Errorf("gh auth asked %d more times, want 0", n-before)
	}
	now = now.Add(recheckNo + time.Second)
	_, _ = a.For(ctx, gitlab)
	if n := strings.Count(read(t, filepath.Join(dir, "args")), "auth\n"); n != before+1 {
		t.Errorf("gh auth asked %d more times after recheckNo, want 1", n-before)
	}

	url, err := a.OpenChange(ctx, repoWithOrigin(t, "https://github.com/acme/app.git"), "b", "", "t", "")
	if err != nil || url != "https://x.example.com/pull/1" {
		t.Errorf("OpenChange = %q, %v", url, err)
	}
}

func TestBudget(t *testing.T) {
	now := time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)
	b := NewBudget(2)
	b.now = func() time.Time { return now }
	for i := range 2 {
		if err := b.take(false); err != nil {
			t.Fatalf("call %d refused: %v", i+1, err)
		}
	}
	if err := b.take(false); !errors.Is(err, ErrRateLimited) {
		t.Errorf("third background call: err = %v, want ErrRateLimited", err)
	}
	if err := b.take(true); err != nil {
		t.Errorf("a call the user asked for: err = %v, want none", err)
	}
	now = now.Add(time.Hour)
	if err := b.take(false); err != nil {
		t.Errorf("next hour: err = %v", err)
	}

	b.pause()
	if err := b.take(true); !errors.Is(err, ErrRateLimited) {
		t.Errorf("paused: err = %v, want ErrRateLimited", err)
	}
	now = now.Add(pauseFor)
	if err := b.take(true); err != nil {
		t.Errorf("after the pause: err = %v", err)
	}

	var none *Budget
	if none.take(false) != nil {
		t.Error("nil budget refused a call")
	}
	none.pause()
}

func TestRateLimitPausesCalls(t *testing.T) {
	ctx := context.Background()
	bin, dir := fakeGH(t, `echo "API rate limit exceeded for user ID 1." >&2; exit 1`)
	g := GitHub{Bin: bin, Budget: NewBudget(100)}
	if _, err := g.ChangeStatus(ctx, t.TempDir(), "https://github.com/a/b/pull/1"); err == nil {
		t.Fatal("want an error")
	}
	if _, err := g.OpenChange(ctx, t.TempDir(), "b", "", "t", ""); !errors.Is(err, ErrRateLimited) {
		t.Errorf("after a rate limit: err = %v, want ErrRateLimited", err)
	}
	if n := strings.Count(read(t, filepath.Join(dir, "args")), "pr\n"); n != 1 {
		t.Errorf("gh ran %d times, want 1", n)
	}
}
