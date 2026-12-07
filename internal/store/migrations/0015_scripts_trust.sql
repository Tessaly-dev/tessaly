-- SPDX-License-Identifier: Apache-2.0
-- The SHA-256 of the repo's scripts file that you trust. Empty means none.
ALTER TABLE repos ADD COLUMN scripts_trusted TEXT NOT NULL DEFAULT '';
