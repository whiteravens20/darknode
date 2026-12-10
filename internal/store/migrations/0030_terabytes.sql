-- Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

-- The files worth taking grew to terabytes, and the gateway with them: every
-- run moves to the gateway a new run starts with, a 2 TB disk and a 100 Gbps
-- modem. The copies already taken keep the sizes they were taken at.
UPDATE gateway SET storage_mb = 2000000, modem_mbps = 100000;
