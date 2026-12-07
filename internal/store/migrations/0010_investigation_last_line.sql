-- Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

-- last_line is the run's newest log line when the walk began. A walk follows
-- the lines its own break-in left, and those before it, never a line a later
-- visit wrote to the same server: that visit is judged by a walk of its own.
-- A walk already under way is given the run's newest line as it stands now.
ALTER TABLE investigation ADD COLUMN last_line bigint;
UPDATE investigation i
SET last_line = COALESCE((SELECT max(l.id) FROM run_log l WHERE l.run_id = i.run_id), 0);
ALTER TABLE investigation ALTER COLUMN last_line SET NOT NULL;
