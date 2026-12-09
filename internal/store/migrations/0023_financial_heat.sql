-- The attention a run's own bank pays to the dirty money spent from it: the
-- heat, and the dirty money spent since the heat last started from nothing,
-- which a fine is a share of.
ALTER TABLE bank_account
    ADD COLUMN heat integer NOT NULL DEFAULT 0 CHECK (heat >= 0),
    ADD COLUMN dirty_spent bigint NOT NULL DEFAULT 0 CHECK (dirty_spent >= 0);
