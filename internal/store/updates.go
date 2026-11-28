// SPDX-License-Identifier: Apache-2.0

package store

import "context"

// updateCheck is "off" when the user turned update checks off in the UI.
// No row means on.
const updateCheck = "update_check"

// UpdateCheck reports whether the UI switch for update checks is on.
func (s *Store) UpdateCheck(ctx context.Context) (bool, error) {
	v, err := s.setting(ctx, updateCheck)
	return v != "off", err
}

// SetUpdateCheck saves the UI switch for update checks.
func (s *Store) SetUpdateCheck(ctx context.Context, on bool) error {
	if on {
		return s.setSetting(ctx, updateCheck, "")
	}
	return s.setSetting(ctx, updateCheck, "off")
}
