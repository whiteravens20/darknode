-- Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

-- How many copies of its evidence a contract to frame somebody has come
-- with: the one sent with it, and each one bought after a piece went to the
-- wrong place.
ALTER TABLE mission ADD COLUMN evidence_copies int NOT NULL DEFAULT 1;
