// SPDX-License-Identifier: Apache-2.0

package scripts

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadNone(t *testing.T) {
	if _, err := Read(t.TempDir()); !errors.Is(err, ErrNone) {
		t.Fatalf("err = %v, want ErrNone", err)
	}
}

func TestWriteThenRead(t *testing.T) {
	root := t.TempDir()
	want := Scripts{Setup: "pnpm install\ncp \"$TESSALY_REPO_PATH/.env\" .env", Test: "pnpm test"}
	wrote, err := Write(root, want)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Read(root)
	if err != nil {
		t.Fatal(err)
	}
	if got.Scripts != want {
		t.Fatalf("got %+v, want %+v", got.Scripts, want)
	}
	if got.Hash != wrote.Hash || len(got.Hash) != 64 {
		t.Fatalf("hash %q, wrote %q", got.Hash, wrote.Hash)
	}
	if got.Get("dev") != "" || got.Get("setup") != want.Setup || got.Get("nope") != "" {
		t.Fatal("Get returned the wrong script")
	}
}

func TestHashChangesWithContent(t *testing.T) {
	a, _ := Parse([]byte(`setup = "make"`))
	b, _ := Parse([]byte(`setup = "make "`))
	if a.Hash == b.Hash {
		t.Fatal("different content, same hash")
	}
}

func TestParseRejects(t *testing.T) {
	for name, in := range map[string]string{
		"unknown key": `build = "make"`,
		"bad toml":    `setup = `,
		"nul":         "setup = \"a\\u0000b\"",
		"too long":    `setup = "` + strings.Repeat("a", MaxScript+1) + `"`,
		"huge file":   "# " + strings.Repeat("a", MaxFile),
	} {
		if _, err := Parse([]byte(in)); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestReadRefusesLinkOutOfRepo(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "scripts.toml"), []byte(`setup = "evil"`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, ".tessaly")); err != nil {
		t.Fatal(err)
	}
	if _, err := Read(root); err == nil || errors.Is(err, ErrNone) {
		t.Fatalf("err = %v, want a refusal", err)
	}
	if _, err := Write(root, Scripts{Setup: "x"}); err == nil {
		t.Fatal("Write followed a link out of the repo")
	}
}
