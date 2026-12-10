-- What a run has made of a server's staff: whether it has looked into
-- somebody, how many times it has tried them for the password, and until
-- what online time of the run they will not talk to it.
CREATE TABLE run_social (
    run_id       bigint NOT NULL REFERENCES run (id) ON DELETE CASCADE,
    server       text NOT NULL,
    person       text NOT NULL,
    analyzed     boolean NOT NULL DEFAULT false,
    tries        integer NOT NULL DEFAULT 0,
    silent_until bigint NOT NULL DEFAULT 0,
    PRIMARY KEY (run_id, server, person)
);
