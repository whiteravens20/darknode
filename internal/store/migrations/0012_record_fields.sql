-- Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

-- A field of a record this run has changed. The catalogue is never written
-- to, so the value written stands beside it, for this run alone; a later
-- change of the same field replaces the earlier one.
CREATE TABLE run_file_field (
    run_id    bigint NOT NULL REFERENCES run (id) ON DELETE CASCADE,
    server    text NOT NULL,
    path      text NOT NULL,
    field     text NOT NULL,
    value     text NOT NULL,
    edited_at timestamptz NOT NULL,
    PRIMARY KEY (run_id, server, path, field)
);
