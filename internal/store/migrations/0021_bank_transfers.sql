-- Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

-- What a run took from the accounts banks hold. An account holds what the
-- catalogue says at the start of each day of the game's clock, less what the
-- run took from it that day. to_account is where the money went: empty for
-- the run's own account.
CREATE TABLE run_bank_transfer (
    id         bigserial PRIMARY KEY,
    run_id     bigint NOT NULL REFERENCES run (id) ON DELETE CASCADE,
    server     text NOT NULL,
    account    text NOT NULL,
    amount     bigint NOT NULL CHECK (amount > 0),
    to_account text NOT NULL DEFAULT '',
    day        date NOT NULL,
    made_at    timestamptz NOT NULL
);
CREATE INDEX run_bank_transfer_day ON run_bank_transfer (run_id, server, account, day);
