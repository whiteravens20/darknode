-- Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

-- A contract to frame somebody names the person and the evidence the client
-- sends with it.
ALTER TABLE mission ADD COLUMN person text NOT NULL DEFAULT '';
ALTER TABLE mission ADD COLUMN evidence text NOT NULL DEFAULT '';

-- Evidence this run planted on a server. The catalogue is never written to:
-- the planted file stands beside it, for this run alone, until the run
-- destroys it like any other. A path can hold planted evidence again once
-- what stood there was destroyed, so a path is not a key.
CREATE TABLE run_planted (
    id         bigserial PRIMARY KEY,
    run_id     bigint NOT NULL REFERENCES run (id) ON DELETE CASCADE,
    mission_id bigint NOT NULL REFERENCES mission (id) ON DELETE CASCADE,
    server     text NOT NULL,
    path       text NOT NULL,
    evidence   text NOT NULL,
    planted_at timestamptz NOT NULL
);
CREATE INDEX run_planted_run ON run_planted (run_id);
