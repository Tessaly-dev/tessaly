// SPDX-License-Identifier: Apache-2.0

package main

import (
	"fmt"
	"io"
	"os"

	"github.com/tessaly-dev/tessaly/internal/hooks"
)

// maxHookInput caps how much of a hook's JSON tess hook reads.
const maxHookInput = 8 << 20

// hook passes the JSON an agent hook gets on stdin to tess serve. Tessaly
// sets the hook up when it starts an agent, with the run's secret and the
// socket in the environment. It always exits 0, so a stopped daemon or a
// bad message never blocks the agent.
func hook(stdin io.Reader, stderr io.Writer) int {
	token, socket := os.Getenv(hooks.EnvToken), os.Getenv(hooks.EnvSocket)
	if token == "" || socket == "" {
		return 0
	}
	in, err := io.ReadAll(io.LimitReader(stdin, maxHookInput))
	if err != nil {
		return 0
	}
	if err := hooks.Send(socket, token, in); err != nil {
		fmt.Fprintf(stderr, "tess hook: %v\n", err)
	}
	return 0
}
