// SPDX-License-Identifier: Apache-2.0

package forge

import (
	"errors"
	"fmt"
	"sync"
	"time"
)

// DefaultPerHour is how many calls Tessaly makes to a code host each hour
// by default: 600 of the 5,000 GitHub gives a signed-in user, who shares
// that limit with every other tool on the same sign-in.
const DefaultPerHour = 600

// pauseFor is how long every call waits after the code host says the rate
// limit is hit.
const pauseFor = 15 * time.Minute

// ErrRateLimited means a call was skipped to save the code host's rate
// limit.
var ErrRateLimited = errors.New("paused to save your GitHub rate limit")

// Budget caps how many background calls Tessaly makes to a code host each
// hour, and pauses every call for a while once the host reports its rate
// limit hit. A nil Budget has no cap. It is safe for concurrent use.
type Budget struct {
	perHour int
	now     func() time.Time

	mu     sync.Mutex
	start  time.Time
	used   int
	paused time.Time
}

// NewBudget returns a Budget of perHour calls.
func NewBudget(perHour int) *Budget {
	return &Budget{perHour: perHour, now: time.Now}
}

// take counts one call. It refuses a background call over the cap, and
// every call while paused. A call with must set is never refused for the
// cap, because the user asked for it.
func (b *Budget) take(must bool) error {
	if b == nil {
		return nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	now := b.now()
	if now.Before(b.paused) {
		return fmt.Errorf("%w until %s", ErrRateLimited, b.paused.Local().Format("15:04"))
	}
	if now.Sub(b.start) >= time.Hour {
		b.start, b.used = now, 0
	}
	if !must && b.used >= b.perHour {
		return fmt.Errorf("%w until %s", ErrRateLimited, b.start.Add(time.Hour).Local().Format("15:04"))
	}
	b.used++
	return nil
}

// pause stops every call for pauseFor.
func (b *Budget) pause() {
	if b == nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.paused = b.now().Add(pauseFor)
}
