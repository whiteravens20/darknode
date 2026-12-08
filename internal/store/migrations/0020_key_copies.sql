-- Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

-- The online time a copy was taken at. A private key taken from its
-- administrator's machine opens its server for a day of play from then, as
-- long as root lasts; a copy taken before this column has none, and no key
-- was taken then.
ALTER TABLE gateway_file ADD COLUMN copied_exposure bigint;
