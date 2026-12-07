// SPDX-License-Identifier: Apache-2.0

// Package envurl reads a URL from an environment variable that moves one
// of Tessaly's outside calls, such as the update check, the Linear API or
// a push service, for tests or self-hosting. Such a URL may carry a key or
// a message, so it must use https, or plain http only on this machine.
package envurl

import (
	"fmt"
	"net/url"
	"os"
)

// Get returns the URL in the environment variable name, or nil when it is
// not set.
func Get(name string) (*url.URL, error) {
	raw := os.Getenv(name)
	if raw == "" {
		return nil, nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("%s %q is not a URL", name, raw)
	}
	local := u.Hostname() == "127.0.0.1" || u.Hostname() == "localhost"
	if u.Scheme != "https" && (u.Scheme != "http" || !local) {
		return nil, fmt.Errorf("%s must use https, or http on 127.0.0.1", name)
	}
	return u, nil
}
