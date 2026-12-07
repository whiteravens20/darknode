-- Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

-- outcome is why a run ended: BUSTED when a live trace reached the gateway,
-- ARREST when an investigation caught up with the player, DEBT when a second
-- window on a debt ran out. It is what a player who comes back to a run that
-- is over is told. A run that ended before the reason was written down has
-- none, and none is made up for it.
ALTER TABLE run ADD COLUMN outcome text CHECK (outcome IN ('BUSTED', 'ARREST', 'DEBT'));
ALTER TABLE run ADD CHECK (outcome IS NULL OR NOT active);
