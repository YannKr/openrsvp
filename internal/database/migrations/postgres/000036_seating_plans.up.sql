-- The seating plan of an event, when the host made one. plan is the JSON of
-- seating.Plan: tables, wishes, and the IDs of people with their table. version
-- counts the changes, so that two co-hosts cannot overwrite each other.
CREATE TABLE seating_plans (
    event_id   TEXT PRIMARY KEY REFERENCES events(id) ON DELETE CASCADE,
    plan       TEXT NOT NULL,
    version    INTEGER NOT NULL,
    updated_at TEXT NOT NULL
);
