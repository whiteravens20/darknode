-- Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

-- When the run decrypted a file. Like a destruction, it is the run's alone:
-- the file reads plain for this run from then on, and stays encrypted in the
-- catalogue and for everybody else.
ALTER TABLE run_file ADD COLUMN decrypted_at timestamptz;
