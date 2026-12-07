-- Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

-- How much the player had played when the run won root on a server: root
-- lasts a stretch of play from there, and is won again once it lapses.
ALTER TABLE run_root ADD COLUMN opened_exposure bigint NOT NULL DEFAULT 0;
