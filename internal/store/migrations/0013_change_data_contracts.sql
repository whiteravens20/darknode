-- Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

-- A contract to change data names the field of a record and the value it
-- wants written there.
ALTER TABLE mission ADD COLUMN field text NOT NULL DEFAULT '';
ALTER TABLE mission ADD COLUMN value text NOT NULL DEFAULT '';
