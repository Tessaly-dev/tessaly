-- SPDX-License-Identifier: Apache-2.0
-- Checkpoints: snapshots of a workspace's files. Each commit lives in the
-- repo under the ref refs/tessaly/checkpoints/<workspace>/<commit>.
CREATE TABLE checkpoints (
	id           INTEGER PRIMARY KEY,
	workspace_id INTEGER NOT NULL REFERENCES workspaces (id) ON DELETE CASCADE,
	at           TEXT NOT NULL,
	reason       TEXT NOT NULL,
	commit_sha   TEXT NOT NULL,
	tree         TEXT NOT NULL,
	files        INTEGER NOT NULL DEFAULT 0,
	added        INTEGER NOT NULL DEFAULT 0,
	removed      INTEGER NOT NULL DEFAULT 0
) STRICT;
CREATE INDEX checkpoints_by_workspace ON checkpoints (workspace_id, id);
