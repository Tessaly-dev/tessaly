-- SPDX-License-Identifier: Apache-2.0
-- The branch a workspace started from, if you picked one. Its pull request
-- goes into that branch. Empty means the repo's HEAD at the time, and a
-- pull request into the default branch.
ALTER TABLE workspaces ADD COLUMN base_branch TEXT NOT NULL DEFAULT '';
