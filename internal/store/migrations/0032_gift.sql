-- Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

-- The universities give an ally one research program, once a run.
ALTER TABLE run ADD COLUMN gift_taken boolean NOT NULL DEFAULT false;
