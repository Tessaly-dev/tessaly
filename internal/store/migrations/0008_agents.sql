-- SPDX-License-Identifier: Apache-2.0
-- Agents added in the UI. Agents from config.toml are not stored here.
-- command and resume are JSON arrays of strings (argv), never shell text.
CREATE TABLE agents (
    name       TEXT PRIMARY KEY,
    command    TEXT NOT NULL,
    resume     TEXT NOT NULL DEFAULT '[]',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
