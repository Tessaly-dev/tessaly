-- SPDX-License-Identifier: Apache-2.0
-- Token prices set in the UI, in US dollars per million tokens. They
-- override the built-in prices for a model.
CREATE TABLE prices (
    model       TEXT PRIMARY KEY,
    input       REAL NOT NULL,
    output      REAL NOT NULL,
    cache_read  REAL NOT NULL,
    cache_write REAL NOT NULL,
    updated_at  TEXT NOT NULL
);
