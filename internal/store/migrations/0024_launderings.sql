-- Dirty money on its way back clean: taken out of the dirty balance when the
-- laundering starts, and paid back less the fee once the run has played long
-- enough. Noticed says a bank looking into the run saw it, and the laundering
-- added to what that bank has on the run.
CREATE TABLE run_laundering (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    run_id     bigint NOT NULL REFERENCES run (id) ON DELETE CASCADE,
    amount     bigint NOT NULL CHECK (amount > 0),
    fee        bigint NOT NULL CHECK (fee >= 0 AND fee <= amount),
    due        bigint NOT NULL,
    noticed    boolean NOT NULL DEFAULT false,
    started_at timestamptz NOT NULL,
    paid_at    timestamptz
);
CREATE INDEX run_laundering_open_idx ON run_laundering (run_id) WHERE paid_at IS NULL;
