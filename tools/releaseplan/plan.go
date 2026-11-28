// SPDX-License-Identifier: Apache-2.0

// Command releaseplan decides which release tags and release branches the
// scheduled "Tag releases" workflow should create today. It only reads git
// and prints a plan. The workflow creates the refs, and each release still
// waits for a maintainer to approve it. See docs/wiki/Releasing.md.
package main

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
)

// Supported is how many minor lines get patch releases: the newest (beta)
// and the one before it (stable).
const Supported = 2

// Repo is the git data the plan needs. Branch and tag names are short names,
// such as "main", "release/0.1" or "v0.1.0".
type Repo interface {
	Tags() ([]string, error)
	Branches() ([]string, error)
	// Rev returns the commit SHA of a branch or tag.
	Rev(ref string) (string, error)
	// Subjects returns the subject lines of commits in from..to. An empty
	// from means every commit reachable from to.
	Subjects(from, to string) ([]string, error)
}

// Action is one ref to create: a tag ("tag") or a release branch ("branch").
type Action struct {
	Kind string
	Name string
	SHA  string
}

func (a Action) String() string { return a.Kind + " " + a.Name + " " + a.SHA }

// Version is a plain release version, vMAJOR.MINOR.PATCH.
type Version struct{ Major, Minor, Patch int }

var versionRE = regexp.MustCompile(`^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)

// ParseVersion accepts only plain versions, so release candidates such as
// v0.2.0-rc.1 never count as a release line.
func ParseVersion(s string) (Version, bool) {
	m := versionRE.FindStringSubmatch(s)
	if m == nil {
		return Version{}, false
	}
	n := func(i int) int { v, _ := strconv.Atoi(m[i]); return v }
	return Version{n(1), n(2), n(3)}, true
}

func (v Version) String() string { return fmt.Sprintf("v%d.%d.%d", v.Major, v.Minor, v.Patch) }

// Line is the minor line, such as "0.1".
func (v Version) Line() string { return fmt.Sprintf("%d.%d", v.Major, v.Minor) }

func less(a, b Version) bool {
	if a.Major != b.Major {
		return a.Major < b.Major
	}
	if a.Minor != b.Minor {
		return a.Minor < b.Minor
	}
	return a.Patch < b.Patch
}

// Lines returns the newest version of each minor line, newest line first.
func Lines(tags []string) []Version {
	newest := map[string]Version{}
	for _, t := range tags {
		v, ok := ParseVersion(t)
		if !ok {
			continue
		}
		if cur, seen := newest[v.Line()]; !seen || less(cur, v) {
			newest[v.Line()] = v
		}
	}
	out := make([]Version, 0, len(newest))
	for _, v := range newest {
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return less(out[j], out[i]) })
	return out
}

// Channels returns the beta release, the newest version of the newest minor
// line, and the stable release, the newest version of the line before it.
// With a single line, both are that line's newest version. Both are empty
// when there is no plain version tag yet.
func Channels(tags []string) (beta, stable string) {
	lines := Lines(tags)
	switch len(lines) {
	case 0:
		return "", ""
	case 1:
		return lines[0].String(), lines[0].String()
	}
	return lines[0].String(), lines[1].String()
}

var featRE = regexp.MustCompile(`^feat(\([^)]*\))?!?:`)

// Plan returns the refs to create today. Every day, each supported line
// whose release branch has commits after its newest tag gets the next patch
// version. On Mondays, if main has a "feat:" commit since the newest minor,
// main's head gets the next minor version and its own release branch.
// A supported line with no release branch yet gets one at its newest tag.
func Plan(r Repo, monday bool) ([]Action, error) {
	tags, err := r.Tags()
	if err != nil {
		return nil, err
	}
	branchList, err := r.Branches()
	if err != nil {
		return nil, err
	}
	branches := map[string]bool{}
	for _, b := range branchList {
		branches[b] = true
	}

	lines := Lines(tags)
	var actions []Action
	for i, v := range lines {
		if i == Supported {
			break
		}
		branch := "release/" + v.Line()
		if !branches[branch] {
			sha, err := r.Rev(v.String())
			if err != nil {
				return nil, err
			}
			actions = append(actions, Action{"branch", branch, sha})
			continue
		}
		fixes, err := r.Subjects(v.String(), branch)
		if err != nil {
			return nil, err
		}
		if len(fixes) == 0 {
			continue
		}
		sha, err := r.Rev(branch)
		if err != nil {
			return nil, err
		}
		next := Version{v.Major, v.Minor, v.Patch + 1}
		actions = append(actions, Action{"tag", next.String(), sha})
	}

	if !monday {
		return actions, nil
	}
	since, next := "", Version{0, 1, 0}
	if len(lines) > 0 {
		newest := lines[0]
		since = Version{newest.Major, newest.Minor, 0}.String()
		next = Version{newest.Major, newest.Minor + 1, 0}
	}
	subjects, err := r.Subjects(since, "main")
	if err != nil {
		return nil, err
	}
	for _, s := range subjects {
		if featRE.MatchString(s) {
			sha, err := r.Rev("main")
			if err != nil {
				return nil, err
			}
			actions = append(actions,
				Action{"tag", next.String(), sha},
				Action{"branch", "release/" + next.Line(), sha})
			break
		}
	}
	return actions, nil
}
