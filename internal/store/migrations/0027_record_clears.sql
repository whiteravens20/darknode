-- The criminal records a run cleared: on the server that keeps them or on
-- the one they are backed up to, whose, and at what play time — which is
-- what decides whether the backup has put the record back.
CREATE TABLE run_record_clear (
    id       bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    run_id   bigint NOT NULL REFERENCES run (id) ON DELETE CASCADE,
    server   text NOT NULL,
    person   text NOT NULL,
    exposure bigint NOT NULL
);
CREATE INDEX run_record_clear_run_idx ON run_record_clear (run_id);
