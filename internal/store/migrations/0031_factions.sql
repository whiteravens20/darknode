-- Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

-- How each faction regards a run, from -100 to +100. A faction without a row
-- regards the run as nothing either way, which is where every run starts.
CREATE TABLE run_faction (
    run_id   bigint NOT NULL REFERENCES run (id) ON DELETE CASCADE,
    faction  text NOT NULL CHECK (faction IN ('CORPORATE', 'GOVERNMENT', 'UNDERGROUND', 'ACADEMIC')),
    standing integer NOT NULL CHECK (standing BETWEEN -100 AND 100),
    PRIMARY KEY (run_id, faction)
);
