// SPDX-License-Identifier: Apache-2.0

// Package secret keeps the secrets Tessaly needs, such as an API key for an
// issue tracker. Every secret goes through Store, so other backends, such
// as a vault, can plug in later without changing the features that use
// them. Secrets are write-only from the API: features read them in the
// daemon, and no route returns one.
package secret

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/zalando/go-keyring"
)

// Store keeps secrets by name.
type Store interface {
	// Get returns the secret, or "" if there is none.
	Get(ctx context.Context, name string) (string, error)
	// Set saves the secret, replacing any older value.
	Set(ctx context.Context, name, value string) error
	// Delete removes the secret. Removing one that is not there is not an
	// error.
	Delete(ctx context.Context, name string) error
}

// ErrBadName means a secret name is not 1 to 64 of [a-z0-9-].
var ErrBadName = errors.New("a secret name is 1 to 64 lower-case letters, digits and dashes")

// ErrBadValue means a secret is empty, too long or holds a line break or
// NUL byte.
var ErrBadValue = errors.New("a secret is 1 to 4096 bytes on one line")

var nameRE = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)

// KeychainEnv set to "off" makes tess serve keep secrets in files only.
const KeychainEnv = "TESSALY_KEYCHAIN"

// service is the keychain service every Tessaly secret is saved under.
const service = "tessaly"

// Local keeps secrets in the OS keychain: the macOS Keychain, or the
// Secret Service on desktop Linux. Where there is no keychain, as in
// Docker, WSL2 or on a Pi, it keeps each secret in a 0600 file in Dir,
// which Tessaly creates with mode 0700.
type Local struct {
	// Dir holds the fallback files, such as ~/.tessaly/secrets.
	Dir string
	// NoKeychain skips the keychain and uses files only.
	NoKeychain bool
}

// Get reads the keychain first, then the file.
func (l Local) Get(_ context.Context, name string) (string, error) {
	if !nameRE.MatchString(name) {
		return "", ErrBadName
	}
	if !l.NoKeychain {
		if v, err := keyring.Get(service, name); err == nil {
			return v, nil
		}
		// No entry, or no keychain: look in the file.
	}
	b, err := os.ReadFile(filepath.Join(l.Dir, name)) // #nosec G304 -- name matches nameRE.
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read secret %s: %w", name, err)
	}
	return strings.TrimSuffix(string(b), "\n"), nil
}

// Set saves to the keychain, and falls back to a file when there is none.
func (l Local) Set(_ context.Context, name, value string) error {
	if !nameRE.MatchString(name) {
		return ErrBadName
	}
	if value == "" || len(value) > 4096 || strings.ContainsAny(value, "\x00\r\n") {
		return ErrBadValue
	}
	if !l.NoKeychain && keyring.Set(service, name, value) == nil {
		// The keychain has it now, so drop any older copy in a file.
		return l.removeFile(name)
	}
	return l.writeFile(name, value)
}

// Delete removes the secret from the keychain and the file.
func (l Local) Delete(_ context.Context, name string) error {
	if !nameRE.MatchString(name) {
		return ErrBadName
	}
	if !l.NoKeychain {
		// An error means no entry or no keychain. Either way the file is
		// the only other place the secret can be.
		_ = keyring.Delete(service, name)
	}
	return l.removeFile(name)
}

func (l Local) removeFile(name string) error {
	if err := os.Remove(filepath.Join(l.Dir, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove secret %s: %w", name, err)
	}
	return nil
}

// writeFile writes a new 0600 file and renames it into place, so it never
// follows a symlink and is never readable by others.
func (l Local) writeFile(name, value string) error {
	if err := os.MkdirAll(l.Dir, 0o700); err != nil {
		return fmt.Errorf("save secret %s: %w", name, err)
	}
	// A folder made before keeps its mode, so tighten it. A folder needs
	// the x bit, so 0700 is the least it can have.
	if err := os.Chmod(l.Dir, 0o700); err != nil { // #nosec G302 -- a folder, not a file.
		return fmt.Errorf("save secret %s: %w", name, err)
	}
	f, err := os.CreateTemp(l.Dir, ".tmp-*")
	if err != nil {
		return fmt.Errorf("save secret %s: %w", name, err)
	}
	tmp := f.Name()
	// After the rename the temp name is gone, so this only cleans up a
	// failed write.
	defer func() { _ = os.Remove(tmp) }()
	_, werr := f.WriteString(value + "\n")
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		return fmt.Errorf("save secret %s: %w", name, werr)
	}
	if err := os.Rename(tmp, filepath.Join(l.Dir, name)); err != nil {
		return fmt.Errorf("save secret %s: %w", name, err)
	}
	return nil
}
