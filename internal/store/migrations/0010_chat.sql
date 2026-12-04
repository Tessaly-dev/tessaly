-- SPDX-License-Identifier: Apache-2.0
-- chat is 1 for an agent that speaks ACP, so Tessaly shows it as a chat
-- instead of a terminal. On a workspace it says how the last run talked.
ALTER TABLE agents ADD COLUMN chat INTEGER NOT NULL DEFAULT 0;
ALTER TABLE workspaces ADD COLUMN chat INTEGER NOT NULL DEFAULT 0;
