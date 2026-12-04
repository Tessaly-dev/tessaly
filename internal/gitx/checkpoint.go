// SPDX-License-Identifier: Apache-2.0

package gitx

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// CheckpointRefPrefix starts every ref that holds a checkpoint. Refs under
// refs/tessaly are not branches or tags, so git push and git fetch leave
// them alone unless someone asks for them by name.
const CheckpointRefPrefix = "refs/tessaly/checkpoints/"

// MaxSnapshotFile is the largest new file a snapshot keeps. Bigger new
// files, such as build output that .gitignore misses, are left out, so one
// cannot fill the disk with copies.
const MaxSnapshotFile = 50 << 20

// checkpointEnv names Tessaly as the author of checkpoint commits, so they
// work in repos without a git user set up.
var checkpointEnv = []string{
	"GIT_AUTHOR_NAME=Tessaly", "GIT_AUTHOR_EMAIL=checkpoints@tessaly.invalid",
	"GIT_COMMITTER_NAME=Tessaly", "GIT_COMMITTER_EMAIL=checkpoints@tessaly.invalid",
}

// Snapshot records the work tree at dir as a commit. The commit holds every file git
// does not ignore, tracked or new, staged or not, so .gitignore keeps files
// such as .env out. Its parent is HEAD. Snapshot does not change HEAD, the
// index, the stash or any branch: it builds the commit in a private copy of
// the index. Call Keep to stop git from cleaning the commit away.
func Snapshot(ctx context.Context, dir, message string) (commit, tree string, err error) {
	head, err := Head(ctx, dir)
	if err != nil {
		return "", "", fmt.Errorf("read HEAD: %w", err)
	}
	index, cleanup, err := privateIndex(ctx, dir)
	if err != nil {
		return "", "", err
	}
	defer cleanup()
	o := opts{env: []string{"GIT_INDEX_FILE=" + index}}

	args := []string{"add", "--all", "--", "."}
	big, err := bigNewFiles(ctx, dir)
	if err != nil {
		return "", "", err
	}
	for _, f := range big {
		args = append(args, ":(exclude,literal)"+f)
	}
	if _, err := runOpts(ctx, dir, o, args...); err != nil {
		return "", "", err
	}
	if tree, err = runOpts(ctx, dir, o, "write-tree"); err != nil {
		return "", "", err
	}
	o.env = append(o.env, checkpointEnv...)
	commit, err = runOpts(ctx, dir, o, "commit-tree", "--no-gpg-sign", "-p", head, "-m", message, tree)
	if err != nil {
		return "", "", err
	}
	return commit, tree, nil
}

// Keep points ref, which must start with CheckpointRefPrefix, at commit.
func Keep(ctx context.Context, dir, ref, commit string) error {
	if !strings.HasPrefix(ref, CheckpointRefPrefix) {
		return fmt.Errorf("checkpoint ref %q must start with %s", ref, CheckpointRefPrefix)
	}
	if !commitRE.MatchString(commit) {
		return errors.New("checkpoint is not a commit hash")
	}
	_, err := run(ctx, dir, "update-ref", "-m", "tessaly checkpoint", ref, commit)
	return err
}

// Restore makes the work tree at dir match the checkpoint commit: it writes
// back the files the checkpoint holds and deletes files git does not ignore
// that the checkpoint does not hold. Ignored files, HEAD, the branch and the
// index stay as they are. Take a Snapshot first, so the restore can be
// undone: Restore uses current, that snapshot's tree, to know which files
// exist now.
func Restore(ctx context.Context, dir, current, commit string) error {
	if !commitRE.MatchString(commit) || !commitRE.MatchString(current) {
		return errors.New("checkpoint is not a commit hash")
	}
	index, cleanup, err := privateIndex(ctx, dir)
	if err != nil {
		return err
	}
	defer cleanup()
	o := opts{env: []string{"GIT_INDEX_FILE=" + index}}
	if _, err := runOpts(ctx, dir, o, "read-tree", current); err != nil {
		return err
	}
	// --reset -u moves the work tree from the index (now) to commit (then),
	// deleting files that only exist now.
	_, err = runOpts(ctx, dir, o, "read-tree", "--reset", "-u", commit+"^{tree}")
	return err
}

// DiffStat counts the files changed between two trees or commits, and the
// lines added and removed.
func DiffStat(ctx context.Context, dir, from, to string) (files, added, removed int, err error) {
	out, err := run(ctx, dir, "diff", "--no-ext-diff", "--no-textconv", "--numstat", "-z", "--no-renames", from, to, "--")
	if err != nil {
		return 0, 0, 0, err
	}
	for _, rec := range strings.Split(out, "\x00") {
		fields := strings.SplitN(rec, "\t", 3)
		if len(fields) < 3 {
			continue
		}
		files++
		// Binary files show "-" for both counts.
		a, _ := strconv.Atoi(fields[0])
		r, _ := strconv.Atoi(fields[1])
		added += a
		removed += r
	}
	return files, added, removed, nil
}

// DeleteRef deletes a checkpoint ref. A missing ref is not an error.
func DeleteRef(ctx context.Context, dir, ref string) error {
	if !strings.HasPrefix(ref, CheckpointRefPrefix) {
		return fmt.Errorf("checkpoint ref %q must start with %s", ref, CheckpointRefPrefix)
	}
	if _, err := run(ctx, dir, "show-ref", "--verify", "--quiet", ref); err != nil {
		return nil
	}
	_, err := run(ctx, dir, "update-ref", "-d", ref)
	return err
}

// privateIndex copies the work tree's index to a new private temp file, so
// git can reuse its file stat cache, and returns the copy's path and a
// function that deletes it.
func privateIndex(ctx context.Context, dir string) (string, func(), error) {
	tmp, err := os.MkdirTemp("", "tessaly-index-")
	if err != nil {
		return "", nil, err
	}
	cleanup := func() { _ = os.RemoveAll(tmp) }
	index := filepath.Join(tmp, "index")

	real, err := run(ctx, dir, "rev-parse", "--path-format=absolute", "--git-path", "index")
	if err != nil {
		cleanup()
		return "", nil, err
	}
	if err := copyFile(real, index); err != nil && !errors.Is(err, os.ErrNotExist) {
		cleanup()
		return "", nil, err
	}
	return index, cleanup, nil
}

func copyFile(from, to string) error {
	in, err := os.Open(from) // #nosec G304 -- the repo's own index file.
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) // #nosec G304 -- a file in our own temp folder.
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

// bigNewFiles lists new files that git does not ignore and that are larger
// than MaxSnapshotFile.
func bigNewFiles(ctx context.Context, dir string) ([]string, error) {
	list, err := run(ctx, dir, "ls-files", "--others", "--exclude-standard", "-z")
	if err != nil {
		return nil, err
	}
	var big []string
	for _, f := range strings.Split(list, "\x00") {
		if f == "" {
			continue
		}
		info, err := os.Lstat(filepath.Join(dir, f))
		if err == nil && info.Mode().IsRegular() && info.Size() > MaxSnapshotFile {
			big = append(big, f)
		}
	}
	return big, nil
}
