-- SPDX-License-Identifier: Apache-2.0
-- How much the workspace's agent may do without asking: supervised,
-- auto-edit or full. Workspaces from before this ask about everything.
ALTER TABLE workspaces ADD COLUMN permission_mode TEXT NOT NULL DEFAULT 'supervised';
