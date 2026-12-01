// SPDX-License-Identifier: Apache-2.0

package config

import (
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"regexp"
	"strings"

	"github.com/BurntSushi/toml"
)

// Config is the global config file, ~/.tessaly/config.toml.
type Config struct {
	// Agents maps an agent name to how to run it.
	Agents map[string]Agent `toml:"agents"`
	// PublicURL is another address the browser reaches tess on, such as
	// "https://tess.example.com" behind a reverse proxy or a VPN name. Empty
	// means only localhost. Read it with Public.
	PublicURL string `toml:"public_url"`
	// Updates says whether and how Tessaly looks for new releases.
	Updates Updates `toml:"updates"`
}

// Updates is the [updates] table. Leaving it out means checks run, once a
// day, on the stable channel.
type Updates struct {
	// Check is false to stop Tessaly from looking for new releases at all.
	// The UI then cannot turn checks on. Nil means true.
	Check *bool `toml:"check"`
	// Channel is "stable", "beta" or "nightly". Empty means stable.
	Channel string `toml:"channel"`
}

// Off reports whether config.toml turned update checks off.
func (u Updates) Off() bool { return u.Check != nil && !*u.Check }

// Public returns PublicURL parsed, or nil when it is empty. Load has
// already checked it.
func (c Config) Public() *url.URL {
	if c.PublicURL == "" {
		return nil
	}
	u, err := ParsePublicURL(c.PublicURL)
	if err != nil {
		return nil
	}
	return u
}

// ParsePublicURL checks a public_url: http or https, a host, and nothing
// else, because tess serves the UI at the root of that host.
func ParsePublicURL(s string) (*url.URL, error) {
	u, err := url.Parse(s)
	if err != nil {
		return nil, fmt.Errorf("public_url: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, fmt.Errorf("public_url %q must start with https:// or http://", s)
	}
	if u.Hostname() == "" || u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return nil, fmt.Errorf("public_url %q must be only a scheme and a host, such as https://tess.example.com", s)
	}
	return &url.URL{Scheme: u.Scheme, Host: strings.ToLower(u.Host)}, nil
}

// Agent is an agent CLI that the generic adapter runs.
type Agent struct {
	// Command is the argv to run. It never goes through a shell. An element
	// that is exactly "{prompt}" is replaced by the task prompt.
	Command []string `toml:"command"`
	// Resume is the argv that picks up the agent's last session in the
	// worktree, such as ["claude", "--continue"]. It is optional, and it
	// takes no placeholders, because Tessaly does not keep the prompt.
	Resume []string `toml:"resume"`
	// Chat is true for an agent that speaks ACP, the Agent Client
	// Protocol. Tessaly then shows it as a chat, sends the prompt as the
	// first message, and reopens the last conversation on the next start.
	Chat bool `toml:"chat"`
}

var agentNameRE = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)

// Load reads the config file at path. A missing file gives an empty config.
// Because the file says which programs Tessaly runs, Load refuses a file that
// other users can write.
func Load(path string) (Config, error) {
	var cfg Config
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return cfg, nil
	}
	if err != nil {
		return cfg, err
	}
	if perm := info.Mode().Perm(); perm&0o022 != 0 {
		return cfg, fmt.Errorf("%s has mode %04o, other users can change it. Run: chmod go-w %s", path, perm, path)
	}

	md, err := toml.DecodeFile(path, &cfg)
	if err != nil {
		return cfg, fmt.Errorf("read %s: %w", path, err)
	}
	if undecoded := md.Undecoded(); len(undecoded) > 0 {
		return cfg, fmt.Errorf("read %s: unknown setting %q", path, undecoded[0].String())
	}
	if err := cfg.validate(); err != nil {
		return cfg, fmt.Errorf("read %s: %w", path, err)
	}
	return cfg, nil
}

func (c Config) validate() error {
	if ch := c.Updates.Channel; ch != "" && ch != "stable" && ch != "beta" && ch != "nightly" {
		return fmt.Errorf("updates.channel %q must be \"stable\", \"beta\" or \"nightly\"", ch)
	}
	if c.PublicURL != "" {
		if _, err := ParsePublicURL(c.PublicURL); err != nil {
			return err
		}
	}
	for name, a := range c.Agents {
		if err := CheckAgent(name, a); err != nil {
			return err
		}
	}
	return nil
}

// Limits on an agent's argv, so a bad save cannot store a huge command.
const (
	maxAgentArgs   = 64
	maxAgentArgLen = 4096
)

// CheckAgent checks an agent's name, command and resume command. Both the
// config file and the UI go through it.
func CheckAgent(name string, a Agent) error {
	if !agentNameRE.MatchString(name) {
		return fmt.Errorf("agent name %q must be 1 to 32 lower-case letters, digits or dashes", name)
	}
	if len(a.Command) == 0 || a.Command[0] == "" {
		return fmt.Errorf("agent %q needs a command, such as command = [\"aider\"]", name)
	}
	if err := checkArgs(name, "command", a.Command); err != nil {
		return err
	}
	if len(a.Resume) > 0 && a.Resume[0] == "" {
		return fmt.Errorf("agent %q: resume must start with a program", name)
	}
	if err := checkArgs(name, "resume", a.Resume); err != nil {
		return err
	}
	for _, arg := range a.Resume {
		if arg == "{prompt}" || arg == "{prompt_file}" {
			return fmt.Errorf("agent %q: resume cannot use %s, because Tessaly does not keep the prompt", name, arg)
		}
	}
	if a.Chat {
		for _, arg := range a.Command {
			if arg == "{prompt}" || arg == "{prompt_file}" {
				return fmt.Errorf("agent %q: a chat agent gets the prompt as its first message, so its command cannot use %s", name, arg)
			}
		}
		if len(a.Resume) > 0 {
			return fmt.Errorf("agent %q: a chat agent reopens its last conversation on its own, so leave resume empty", name)
		}
	}
	return nil
}

func checkArgs(name, field string, argv []string) error {
	if len(argv) > maxAgentArgs {
		return fmt.Errorf("agent %q: %s can have at most %d arguments", name, field, maxAgentArgs)
	}
	for _, arg := range argv {
		if strings.ContainsRune(arg, 0) {
			return fmt.Errorf("agent %q: %s holds a NUL byte", name, field)
		}
		if len(arg) > maxAgentArgLen {
			return fmt.Errorf("agent %q: each %s argument can be at most %d bytes", name, field, maxAgentArgLen)
		}
	}
	return nil
}
