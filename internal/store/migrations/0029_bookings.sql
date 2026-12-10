-- Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

-- The entries the police wrote on an agent's own record: a small offence the
-- trace or a walk caught them at, where it was, what the record says was
-- done there, the month of the game's clock it is dated, and the run's play
-- time at the booking, which decides what a later clearing covers.
CREATE TABLE run_booking (
    id       bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    run_id   bigint NOT NULL REFERENCES run (id) ON DELETE CASCADE,
    server   text NOT NULL,
    offence  text NOT NULL,
    month    text NOT NULL,
    exposure bigint NOT NULL
);
CREATE INDEX run_booking_run ON run_booking (run_id);

-- PRISON is a run that ended with the agent's third entry on the record.
ALTER TABLE run DROP CONSTRAINT run_outcome_check;
ALTER TABLE run ADD CONSTRAINT run_outcome_check CHECK (outcome IN ('BUSTED', 'ARREST', 'DEBT', 'PRISON'));
