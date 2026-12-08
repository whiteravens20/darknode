-- Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

-- What the LogEditor did to a log: the version that last changed where a line
-- of the run's says it came from — which says whether the change shows — and
-- when, which says whether it came after a contract was taken on.
ALTER TABLE run_log ADD COLUMN edited_with smallint NOT NULL DEFAULT 0 CHECK (edited_with BETWEEN 0 AND 3);
ALTER TABLE run_log ADD COLUMN edited_at timestamptz;

-- The lines somebody else left in a server's log are the catalogue's, the
-- same for every run, and each is known by when it was written, which no
-- other line of that log shares; what this run's LogEditor made of one
-- stands here.
CREATE TABLE run_world_log (
    run_id      bigint NOT NULL REFERENCES run (id) ON DELETE CASCADE,
    server      text NOT NULL,
    written     timestamptz NOT NULL,
    source      text NOT NULL,
    edited_with smallint NOT NULL CHECK (edited_with BETWEEN 1 AND 3),
    edited_at   timestamptz NOT NULL,
    PRIMARY KEY (run_id, server, written)
);
