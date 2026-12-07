// SPDX-License-Identifier: Apache-2.0

// Package scripts reads and writes a repo's scripts file,
// .tessaly/scripts.toml. It names shell commands for each workspace of the
// repo: setup runs when a workspace is created, and dev, test and cleanup
// run when you press their buttons.
//
// The file lives in the repo, so anyone who can change the repo can change
// it. Tessaly runs it only once you trust its exact content, by its
// SHA-256 hash. Any change needs your trust again.
package scripts

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"
)

// Path is where the file sits, relative to the repo root.
const Path = ".tessaly/scripts.toml"

// MaxFile caps the file size.
const MaxFile = 16 << 10

// MaxScript caps one script.
const MaxScript = 4 << 10

// Names lists the scripts, in the order the UI shows them.
var Names = []string{"setup", "dev", "test", "cleanup"}

// Scripts holds one shell command per name. Empty means none.
type Scripts struct {
	Setup   string `toml:"setup,omitempty" json:"setup"`
	Dev     string `toml:"dev,omitempty" json:"dev"`
	Test    string `toml:"test,omitempty" json:"test"`
	Cleanup string `toml:"cleanup,omitempty" json:"cleanup"`
}

// Get returns the script called name, or "" if there is none.
func (s Scripts) Get(name string) string {
	switch name {
	case "setup":
		return s.Setup
	case "dev":
		return s.Dev
	case "test":
		return s.Test
	case "cleanup":
		return s.Cleanup
	}
	return ""
}

// Check reports a script that is too long or holds a NUL byte.
func (s Scripts) Check() error {
	for _, name := range Names {
		v := s.Get(name)
		if len(v) > MaxScript {
			return fmt.Errorf("the %s script is longer than %d bytes", name, MaxScript)
		}
		if strings.ContainsRune(v, 0) {
			return fmt.Errorf("the %s script holds a NUL byte", name)
		}
	}
	return nil
}

// File is the scripts file as read from disk.
type File struct {
	Scripts
	// Content is the file as it is on disk, so you can see what you trust.
	Content string
	// Hash is the SHA-256 of Content, in hex.
	Hash string
}

// ErrNone means the repo has no scripts file.
var ErrNone = errors.New("this repository has no scripts file")

// Parse reads the file content b.
func Parse(b []byte) (File, error) {
	if len(b) > MaxFile {
		return File{}, fmt.Errorf("%s is larger than %d bytes", Path, MaxFile)
	}
	var s Scripts
	md, err := toml.Decode(string(b), &s)
	if err != nil {
		return File{}, fmt.Errorf("%s: %w", Path, err)
	}
	if extra := md.Undecoded(); len(extra) > 0 {
		return File{}, fmt.Errorf("%s: unknown key %q. Use setup, dev, test or cleanup", Path, extra[0].String())
	}
	if err := s.Check(); err != nil {
		return File{}, fmt.Errorf("%s: %w", Path, err)
	}
	sum := sha256.Sum256(b)
	return File{Scripts: s, Content: string(b), Hash: hex.EncodeToString(sum[:])}, nil
}

// Read reads the scripts file of the repo at root. It returns ErrNone when
// there is none. It never follows a link out of the repo.
func Read(root string) (File, error) {
	r, err := os.OpenRoot(root)
	if err != nil {
		return File{}, fmt.Errorf("open repo: %w", err)
	}
	defer func() { _ = r.Close() }()
	f, err := r.Open(Path)
	if errors.Is(err, fs.ErrNotExist) {
		return File{}, ErrNone
	}
	if err != nil {
		return File{}, fmt.Errorf("read %s: %w", Path, err)
	}
	defer func() { _ = f.Close() }()
	b, err := io.ReadAll(io.LimitReader(f, MaxFile+1))
	if err != nil {
		return File{}, fmt.Errorf("read %s: %w", Path, err)
	}
	return Parse(b)
}

// Format returns the file content for s.
func Format(s Scripts) []byte {
	var buf bytes.Buffer
	buf.WriteString("# Scripts Tessaly runs in each workspace of this repo.\n")
	buf.WriteString("# setup runs when a workspace is created. dev, test and cleanup run from\n")
	buf.WriteString("# buttons in the workspace. Each runs with sh in the workspace folder.\n")
	_ = toml.NewEncoder(&buf).Encode(s)
	return buf.Bytes()
}

// Write saves s as the scripts file of the repo at root and returns it as
// read back. It never follows a link out of the repo.
func Write(root string, s Scripts) (File, error) {
	if err := s.Check(); err != nil {
		return File{}, err
	}
	r, err := os.OpenRoot(root)
	if err != nil {
		return File{}, fmt.Errorf("open repo: %w", err)
	}
	defer func() { _ = r.Close() }()
	if err := r.MkdirAll(filepath.Dir(Path), 0o755); err != nil {
		return File{}, fmt.Errorf("create %s: %w", filepath.Dir(Path), err)
	}
	b := Format(s)
	if err := r.WriteFile(Path, b, 0o644); err != nil {
		return File{}, fmt.Errorf("write %s: %w", Path, err)
	}
	return Parse(b)
}
