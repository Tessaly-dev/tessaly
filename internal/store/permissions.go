// SPDX-License-Identifier: Apache-2.0

package store

import "context"

// permissionMode is the permission mode new workspaces start in. No row
// means supervised.
const permissionMode = "permission_mode"

// PermissionMode returns the permission mode new workspaces start in.
func (s *Store) PermissionMode(ctx context.Context) (string, error) {
	v, err := s.setting(ctx, permissionMode)
	if v == "" {
		v = "supervised"
	}
	return v, err
}

// SetPermissionMode saves the permission mode new workspaces start in.
func (s *Store) SetPermissionMode(ctx context.Context, mode string) error {
	if mode == "supervised" {
		mode = ""
	}
	return s.setSetting(ctx, permissionMode, mode)
}
