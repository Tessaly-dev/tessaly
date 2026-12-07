-- SPDX-License-Identifier: Apache-2.0
-- The branch on origin that shipping pushes to, for a workspace started
-- from an open pull request. Empty means a branch named like the
-- workspace's own.
ALTER TABLE workspaces ADD COLUMN push_branch TEXT NOT NULL DEFAULT '';
