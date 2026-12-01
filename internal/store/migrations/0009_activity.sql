-- SPDX-License-Identifier: Apache-2.0
-- The activity log: one row per event Tessaly saw in a workspace. The event
-- bus (internal/events) writes it, after it removes secrets from the text.
-- data is a JSON object of strings.
CREATE TABLE activity (
	id           INTEGER PRIMARY KEY,
	workspace_id INTEGER NOT NULL REFERENCES workspaces (id) ON DELETE CASCADE,
	at           TEXT NOT NULL,
	kind         TEXT NOT NULL,
	summary      TEXT NOT NULL,
	data         TEXT NOT NULL DEFAULT '{}'
) STRICT;
CREATE INDEX activity_by_workspace ON activity (workspace_id, id);
