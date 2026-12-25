-- The people of a party, when a guest or the host described them. A party of
-- which only the number is known (attendees.plus_ones) has no rows here.
-- Otherwise it has one row for each person, 1 + plus_ones in all.
--
-- Position 0 is the guest who replied. An empty name there means the guest's own
-- name, and the guest's diet note and answers stay in attendees and
-- attendee_answers. For the others, answers holds {"question id": "answer"}.
CREATE TABLE party_people (
    id            TEXT PRIMARY KEY,
    attendee_id   TEXT NOT NULL REFERENCES attendees(id) ON DELETE CASCADE,
    position      INTEGER NOT NULL,
    name          TEXT NOT NULL DEFAULT '',
    is_child      INTEGER NOT NULL DEFAULT 0,
    dietary_notes TEXT NOT NULL DEFAULT '',
    answers       TEXT NOT NULL DEFAULT '{}',
    created_at    TEXT NOT NULL,
    updated_at    TEXT NOT NULL
);

CREATE INDEX idx_party_people_attendee_id ON party_people(attendee_id);

ALTER TABLE events ADD COLUMN named_guests_enabled INTEGER NOT NULL DEFAULT 0;
ALTER TABLE event_series ADD COLUMN named_guests_enabled INTEGER NOT NULL DEFAULT 0;
ALTER TABLE event_questions ADD COLUMN per_person INTEGER NOT NULL DEFAULT 0;
