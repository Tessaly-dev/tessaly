// SPDX-License-Identifier: Apache-2.0

package gitx

import (
	"context"
	"errors"
	"strconv"
	"strings"
)

// MaxBranches caps how many branches Branches returns.
const MaxBranches = 1000

// Branch is a local branch, such as "main", or a remote-tracking branch,
// such as "origin/release".
type Branch struct {
	Name string `json:"name"`
	// Remote is true for a remote-tracking branch.
	Remote bool `json:"remote,omitempty"`
}

// ErrNoBranch means the repo has no branch with that name.
var ErrNoBranch = errors.New("the repository has no branch with that name")

// Branches returns the branch HEAD is on, or "" when HEAD is detached, and
// the repo's local and remote-tracking branches, local ones first. It
// leaves out remote HEAD pointers such as "origin/HEAD".
func Branches(ctx context.Context, repo string) (current string, list []Branch, err error) {
	current, _ = run(ctx, repo, "symbolic-ref", "--quiet", "--short", "HEAD")
	out, err := run(ctx, repo, "for-each-ref", "--format=%(refname)", "refs/heads", "refs/remotes")
	if err != nil {
		return "", nil, err
	}
	list = []Branch{}
	for _, ref := range strings.Split(out, "\n") {
		if len(list) == MaxBranches {
			break
		}
		if name, ok := strings.CutPrefix(ref, "refs/heads/"); ok {
			list = append(list, Branch{Name: name})
		} else if name, ok := strings.CutPrefix(ref, "refs/remotes/"); ok && !strings.HasSuffix(name, "/HEAD") {
			list = append(list, Branch{Name: name, Remote: true})
		}
	}
	return current, list, nil
}

// BranchCommit returns the commit at the tip of the branch named name, as
// Branches lists it, and whether that is a remote-tracking branch. A local
// branch wins over a remote-tracking branch of the same name. Only names
// Branches lists are accepted, so name can never be read as an option or a
// revision expression.
func BranchCommit(ctx context.Context, repo, name string) (commit string, remote bool, err error) {
	_, list, err := Branches(ctx, repo)
	if err != nil {
		return "", false, err
	}
	found := false
	for _, b := range list {
		if b.Name == name && (!found || !b.Remote) {
			found, remote = true, b.Remote
		}
	}
	if !found {
		return "", false, ErrNoBranch
	}
	ref := "refs/heads/" + name
	if remote {
		ref = "refs/remotes/" + name
	}
	commit, err = run(ctx, repo, "rev-parse", "--verify", "--quiet", "--end-of-options", ref+"^{commit}")
	return commit, remote, err
}

// TargetBranch returns the branch on remote that a pull request from a
// workspace started at base should go into: base itself for a local
// branch, and the name without "remote/" for one of remote's branches. It
// returns "" for an empty base or another remote's branch, which means the
// default branch.
func TargetBranch(base string, remoteBranch bool, remote string) string {
	if !remoteBranch {
		return base
	}
	name, _ := strings.CutPrefix(base, remote+"/")
	if name == base {
		return ""
	}
	return name
}

// ErrBadBranchName means a name is not one git takes for a branch.
var ErrBadBranchName = errors.New("not a valid branch name")

// CheckBranchName asks git whether name is a valid branch name. Names
// that start with "-" are refused too, so none can be read as an option.
func CheckBranchName(ctx context.Context, dir, name string) error {
	if name == "" || strings.HasPrefix(name, "-") {
		return ErrBadBranchName
	}
	// The argument starts with "refs/", so it cannot be read as an option.
	if _, err := run(ctx, dir, "check-ref-format", "refs/heads/"+name); err != nil {
		return ErrBadBranchName
	}
	return nil
}

// FetchPull fetches GitHub pull request number from remote into the repo,
// without making a ref for it, and checks that commit, the head the code
// host reported, is now there. If the pull request moved on since, the
// commit may be missing, and FetchPull says to try again.
func FetchPull(ctx context.Context, repo, remote string, number int, commit string) error {
	if number < 1 || !commitRE.MatchString(commit) {
		return errors.New("bad pull request number or commit")
	}
	if _, err := runOpts(ctx, repo, opts{timeout: pushTimeout}, "fetch", "--quiet", "--no-tags", "--no-write-fetch-head",
		"--", remote, "refs/pull/"+strconv.Itoa(number)+"/head"); err != nil {
		return err
	}
	if _, err := run(ctx, repo, "cat-file", "-e", commit+"^{commit}"); err != nil {
		return errors.New("the pull request changed while Tessaly fetched it. Try again")
	}
	return nil
}
