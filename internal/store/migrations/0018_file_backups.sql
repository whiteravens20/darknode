-- Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

-- How much the run had played when it destroyed a file. The owner puts the
-- file back from a backup once the run has played a day more, so it is gone
-- only until then. A file destroyed before this column existed starts its
-- day now.
ALTER TABLE run_file ADD COLUMN deleted_exposure bigint;
UPDATE run_file SET deleted_exposure = run.exposure_seconds
    FROM run WHERE run.id = run_file.run_id AND run_file.deleted;
