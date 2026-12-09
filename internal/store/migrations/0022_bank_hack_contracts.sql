-- Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

-- A contract to move money out of a bank names the client's own account as
-- well, where the money is to go: empty for every other contract.
ALTER TABLE mission ADD COLUMN to_account text NOT NULL DEFAULT '';
