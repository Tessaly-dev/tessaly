// SPDX-License-Identifier: Apache-2.0

package secret

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zalando/go-keyring"
)

func TestFile(t *testing.T) {
	ctx := context.Background()
	l := Local{Dir: filepath.Join(t.TempDir(), "secrets"), NoKeychain: true}
	if v, err := l.Get(ctx, "linear-api-key"); err != nil || v != "" {
		t.Fatalf("Get() = %q, %v", v, err)
	}
	if err := l.Set(ctx, "linear-api-key", "one"); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]os.FileMode{l.Dir: 0o700, filepath.Join(l.Dir, "linear-api-key"): 0o600} {
		if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != want {
			t.Errorf("%s mode %v, %v; want %v", path, fi.Mode().Perm(), err, want)
		}
	}
	if v, _ := l.Get(ctx, "linear-api-key"); v != "one" {
		t.Errorf("Get() = %q", v)
	}
	if err := l.Delete(ctx, "linear-api-key"); err != nil {
		t.Fatal(err)
	}
	if v, _ := l.Get(ctx, "linear-api-key"); v != "" {
		t.Errorf("Get() after Delete = %q", v)
	}
	if err := l.Delete(ctx, "linear-api-key"); err != nil {
		t.Errorf("second Delete: %v", err)
	}
}

func TestFileReplacesSymlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "elsewhere")
	if err := os.WriteFile(target, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	l := Local{Dir: filepath.Join(dir, "secrets"), NoKeychain: true}
	if err := os.MkdirAll(l.Dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(l.Dir, "k")); err != nil {
		t.Fatal(err)
	}
	if err := l.Set(context.Background(), "k", "new"); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(target); string(b) != "keep" {
		t.Errorf("wrote through the symlink: %q", b)
	}
}

func TestRejects(t *testing.T) {
	ctx := context.Background()
	l := Local{Dir: t.TempDir(), NoKeychain: true}
	for _, name := range []string{"", "../x", "A", "a/b", "-x", strings.Repeat("a", 65)} {
		if err := l.Set(ctx, name, "v"); !errors.Is(err, ErrBadName) {
			t.Errorf("Set(%q) = %v", name, err)
		}
		if _, err := l.Get(ctx, name); !errors.Is(err, ErrBadName) {
			t.Errorf("Get(%q) = %v", name, err)
		}
	}
	for _, v := range []string{"", "a\nb", "a\x00", strings.Repeat("a", 4097)} {
		if err := l.Set(ctx, "k", v); !errors.Is(err, ErrBadValue) {
			t.Errorf("Set(value %q) = %v", v, err)
		}
	}
}

func TestKeychain(t *testing.T) {
	keyring.MockInit()
	ctx := context.Background()
	l := Local{Dir: t.TempDir()}
	// An older copy in a file goes once the keychain has the new one.
	if err := os.WriteFile(filepath.Join(l.Dir, "k"), []byte("old\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := l.Set(ctx, "k", "new"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(l.Dir, "k")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("old file kept: %v", err)
	}
	if v, _ := l.Get(ctx, "k"); v != "new" {
		t.Errorf("Get() = %q", v)
	}
	if err := l.Delete(ctx, "k"); err != nil {
		t.Fatal(err)
	}
	if v, _ := l.Get(ctx, "k"); v != "" {
		t.Errorf("Get() after Delete = %q", v)
	}
}

func TestFallsBackToFile(t *testing.T) {
	keyring.MockInitWithError(errors.New("no keychain"))
	ctx := context.Background()
	l := Local{Dir: t.TempDir()}
	if err := l.Set(ctx, "k", "v"); err != nil {
		t.Fatal(err)
	}
	if v, _ := l.Get(ctx, "k"); v != "v" {
		t.Errorf("Get() = %q", v)
	}
}
