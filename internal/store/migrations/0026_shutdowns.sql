-- The servers a run took down: when, and from when to when of the run's play
-- time it is down. A server is down while the run's play time is before
-- `back`.
CREATE TABLE run_shutdown (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    run_id     bigint NOT NULL REFERENCES run (id) ON DELETE CASCADE,
    server     text NOT NULL,
    made_at    timestamptz NOT NULL,
    down       bigint NOT NULL,
    back       bigint NOT NULL CHECK (back > down)
);
CREATE INDEX run_shutdown_run_idx ON run_shutdown (run_id, server);
