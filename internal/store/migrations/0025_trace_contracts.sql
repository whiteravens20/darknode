-- A contract to trace a hacker names the moment somebody broke into its
-- target, and keeps the servers they came through, the nearest first; both
-- are empty for every other contract. Where they came from in the end is its
-- value, never shown.
ALTER TABLE mission
    ADD COLUMN moment timestamptz,
    ADD COLUMN route text[] NOT NULL DEFAULT '{}';
