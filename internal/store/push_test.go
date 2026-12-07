// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"errors"
	"strconv"
	"testing"
)

func TestPushSubscriptionCap(t *testing.T) {
	s, _ := openTest(t)
	ctx := context.Background()
	add := func(n int) error {
		p := PushSubscription{Endpoint: "https://fcm.googleapis.com/fcm/send/" + strconv.Itoa(n), P256DH: "k", Auth: "a", Label: "B"}
		return s.AddPushSubscription(ctx, &p)
	}
	for i := range MaxPushSubscriptions {
		if err := add(i); err != nil {
			t.Fatal(err)
		}
	}
	if err := add(MaxPushSubscriptions); !errors.Is(err, ErrTooManyBrowsers) {
		t.Fatalf("one over the cap = %v, want ErrTooManyBrowsers", err)
	}
	// A browser already on the list can still renew its keys.
	if err := add(0); err != nil {
		t.Fatalf("renew = %v", err)
	}
	if list, _ := s.PushSubscriptions(ctx); len(list) != MaxPushSubscriptions {
		t.Errorf("len = %d, want %d", len(list), MaxPushSubscriptions)
	}
}
