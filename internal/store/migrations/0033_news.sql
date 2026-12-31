-- Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

-- The break-ins the news wrote about, the same for every player. A headline
-- names the server and what was done there, and never whose doing it was:
-- nothing here leads to a run or to an account.
CREATE TABLE headline (
    id      bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    -- at is when the organisation noticed, on the game's clock.
    at      timestamptz NOT NULL,
    server  text NOT NULL,
    offence text NOT NULL
);
CREATE INDEX headline_at_idx ON headline (at);

-- The bounties a run was paid, each once. event is the number of the world
-- event that offered it.
CREATE TABLE run_bounty (
    run_id  bigint NOT NULL REFERENCES run (id) ON DELETE CASCADE,
    event   bigint NOT NULL,
    amount  bigint NOT NULL CHECK (amount > 0),
    paid_at timestamptz NOT NULL,
    PRIMARY KEY (run_id, event)
);

-- noticed is the run's online time when the organisation noticed something
-- loud: for a day of play after it, it is on its guard against the run. It is
-- NULL for a walk that has not begun yet, and for one with nothing loud to it.
ALTER TABLE investigation ADD COLUMN noticed bigint;
CREATE INDEX investigation_run_idx ON investigation (run_id);
