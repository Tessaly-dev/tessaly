-- SPDX-License-Identifier: Apache-2.0
-- Browsers that asked for push notifications. The endpoint is the browser
-- vendor's push service URL for this browser. p256dh and auth are the
-- browser's keys, which encrypt every message so the push service cannot
-- read it.
CREATE TABLE push_subscriptions (
    id         INTEGER PRIMARY KEY,
    endpoint   TEXT NOT NULL UNIQUE,
    p256dh     TEXT NOT NULL,
    auth       TEXT NOT NULL,
    label      TEXT NOT NULL,
    created_at TEXT NOT NULL
);
