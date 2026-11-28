// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
)

// fakeRepo answers Subjects from a map keyed "from..to".
type fakeRepo struct {
	tags     []string
	branches []string
	revs     map[string]string
	subjects map[string][]string
}

func (f fakeRepo) Tags() ([]string, error)     { return f.tags, nil }
func (f fakeRepo) Branches() ([]string, error) { return f.branches, nil }
func (f fakeRepo) Rev(r string) (string, error) {
	return f.revs[r], nil
}
func (f fakeRepo) Subjects(from, to string) ([]string, error) {
	return f.subjects[from+".."+to], nil
}

func TestParseVersion(t *testing.T) {
	for in, ok := range map[string]bool{
		"v0.1.0": true, "v1.20.3": true,
		"v0.2.0-rc.1": false, "0.1.0": false, "v01.1.0": false, "v0.1": false, "v0.1.0;x": false,
	} {
		if _, got := ParseVersion(in); got != ok {
			t.Errorf("ParseVersion(%q) ok = %v, want %v", in, got, ok)
		}
	}
}

func TestLines(t *testing.T) {
	got := Lines([]string{"v0.1.0", "v0.1.2", "v0.2.0", "v0.10.0", "v0.3.0-rc.1", "v0.1.1"})
	want := []Version{{0, 10, 0}, {0, 2, 0}, {0, 1, 2}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Lines = %v, want %v", got, want)
	}
}

func TestChannels(t *testing.T) {
	for _, tt := range []struct {
		tags         []string
		beta, stable string
	}{
		{nil, "", ""},
		{[]string{"v0.1.0-rc.1"}, "", ""},
		{[]string{"v0.1.0", "v0.1.1"}, "v0.1.1", "v0.1.1"},
		{[]string{"v0.1.0", "v0.1.4", "v0.2.0", "v0.2.1", "v0.3.0-rc.1"}, "v0.2.1", "v0.1.4"},
		{[]string{"v0.1.9", "v0.2.3", "v0.3.0"}, "v0.3.0", "v0.2.3"},
	} {
		beta, stable := Channels(tt.tags)
		if beta != tt.beta || stable != tt.stable {
			t.Errorf("Channels(%v) = %s, %s, want %s, %s", tt.tags, beta, stable, tt.beta, tt.stable)
		}
	}
}

func TestPlan(t *testing.T) {
	tests := []struct {
		name   string
		repo   fakeRepo
		monday bool
		want   []Action
	}{
		{
			name: "first minor on a Monday",
			repo: fakeRepo{
				revs:     map[string]string{"main": "m"},
				subjects: map[string][]string{"..main": {"feat: first"}},
			},
			monday: true,
			want:   []Action{{"tag", "v0.1.0", "m"}, {"branch", "release/0.1", "m"}},
		},
		{
			name: "creates the branch for a line tagged by hand",
			repo: fakeRepo{
				tags: []string{"v0.1.0-rc.1", "v0.1.0"},
				revs: map[string]string{"v0.1.0": "a"},
			},
			want: []Action{{"branch", "release/0.1", "a"}},
		},
		{
			name: "no fixes means no patch",
			repo: fakeRepo{tags: []string{"v0.1.0"}, branches: []string{"release/0.1"}},
		},
		{
			name: "daily patch from the release branch",
			repo: fakeRepo{
				tags:     []string{"v0.1.0", "v0.1.1"},
				branches: []string{"release/0.1"},
				revs:     map[string]string{"release/0.1": "b"},
				subjects: map[string][]string{"v0.1.1..release/0.1": {"fix: crash"}},
			},
			want: []Action{{"tag", "v0.1.2", "b"}},
		},
		{
			name: "no minor on other days",
			repo: fakeRepo{
				tags:     []string{"v0.1.0"},
				branches: []string{"release/0.1"},
				subjects: map[string][]string{"v0.1.0..main": {"feat: new"}},
			},
		},
		{
			name: "no minor without a feat commit",
			repo: fakeRepo{
				tags:     []string{"v0.1.0"},
				branches: []string{"release/0.1"},
				subjects: map[string][]string{"v0.1.0..main": {"fix: a", "docs: b", "feature: not conventional"}},
			},
			monday: true,
		},
		{
			name: "Monday with patches for both lines, then a minor that ends the oldest line",
			repo: fakeRepo{
				tags:     []string{"v0.1.0", "v0.1.3", "v0.2.0", "v0.2.1"},
				branches: []string{"release/0.1", "release/0.2"},
				revs:     map[string]string{"main": "m", "release/0.1": "p1", "release/0.2": "p2"},
				subjects: map[string][]string{
					"v0.1.3..release/0.1": {"fix: x"},
					"v0.2.1..release/0.2": {"fix: x"},
					"v0.2.0..main":        {"fix: x", "feat(ui): y"},
				},
			},
			monday: true,
			want: []Action{
				{"tag", "v0.2.2", "p2"},
				{"tag", "v0.1.4", "p1"},
				{"tag", "v0.3.0", "m"},
				{"branch", "release/0.3", "m"},
			},
		},
		{
			name: "only the two newest lines get patches",
			repo: fakeRepo{
				tags:     []string{"v0.1.0", "v0.2.0", "v0.3.0"},
				branches: []string{"release/0.1", "release/0.2", "release/0.3"},
				revs:     map[string]string{"release/0.1": "old"},
				subjects: map[string][]string{"v0.1.0..release/0.1": {"fix: x"}},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Plan(tt.repo, tt.monday)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("Plan = %v, want %v", got, tt.want)
			}
		})
	}
}

// TestGitRepo runs the plan against a real clone, the way the workflow does.
func TestGitRepo(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := t.TempDir()
	origin, clone := filepath.Join(dir, "origin"), filepath.Join(dir, "clone")
	run := func(in string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = in
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com",
			"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com", "GIT_CONFIG_GLOBAL=/dev/null")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	if err := os.Mkdir(origin, 0o750); err != nil {
		t.Fatal(err)
	}
	run(origin, "init", "-q", "-b", "main")
	run(origin, "commit", "-q", "--allow-empty", "-m", "feat: first")
	run(origin, "tag", "-a", "v0.1.0", "-m", "v0.1.0")
	run(origin, "branch", "release/0.1")
	run(origin, "switch", "-q", "release/0.1")
	run(origin, "commit", "-q", "--allow-empty", "-m", "fix: crash")
	run(origin, "switch", "-q", "main")
	run(origin, "commit", "-q", "--allow-empty", "-m", "feat: more")
	run(dir, "clone", "-q", origin, clone)

	wd, _ := os.Getwd()
	if err := os.Chdir(clone); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chdir(wd) }()

	got, err := Plan(gitRepo{}, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0].Name != "v0.1.1" || got[1].Name != "v0.2.0" || got[2].Name != "release/0.2" {
		t.Fatalf("Plan = %v", got)
	}
	mainSHA, _ := gitRepo{}.Rev("main")
	if got[1].SHA != mainSHA || len(mainSHA) != 40 {
		t.Fatalf("minor SHA = %s, want main %s", got[1].SHA, mainSHA)
	}
}
