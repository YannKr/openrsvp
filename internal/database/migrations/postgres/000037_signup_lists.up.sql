-- Sign-up lists of an event: what guests can bring, or where they can help. An
-- event has none unless the host adds one.
CREATE TABLE signup_lists (
    id         TEXT PRIMARY KEY,
    event_id   TEXT NOT NULL REFERENCES events(id) ON DELETE CASCADE,
    title      TEXT NOT NULL,
    position   INTEGER NOT NULL,
    version    INTEGER NOT NULL DEFAULT 1, -- counts the changes by hosts
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE INDEX idx_signup_lists_event_id ON signup_lists(event_id);

-- The times are "HH:MM" on the day of the event, so they stay right when the
-- event moves to another day or is copied. An end before the start is after
-- midnight. Empty means no time.
CREATE TABLE signup_items (
    id        TEXT PRIMARY KEY,
    list_id   TEXT NOT NULL REFERENCES signup_lists(id) ON DELETE CASCADE,
    name      TEXT NOT NULL,
    note      TEXT NOT NULL DEFAULT '',
    starts_at TEXT NOT NULL DEFAULT '',
    ends_at   TEXT NOT NULL DEFAULT '',
    needed    INTEGER NOT NULL CHECK (needed > 0),
    position  INTEGER NOT NULL
);

CREATE INDEX idx_signup_items_list_id ON signup_items(list_id);

-- Who took what. Only guests with the status 'attending' are here: a change to
-- any other status deletes their rows in the same transaction.
CREATE TABLE signups (
    item_id     TEXT NOT NULL REFERENCES signup_items(id) ON DELETE CASCADE,
    attendee_id TEXT NOT NULL REFERENCES attendees(id) ON DELETE CASCADE,
    quantity    INTEGER NOT NULL CHECK (quantity > 0),
    note        TEXT NOT NULL DEFAULT '',
    created_at  TEXT NOT NULL,
    updated_at  TEXT NOT NULL,
    PRIMARY KEY (item_id, attendee_id)
);

CREATE INDEX idx_signups_attendee_id ON signups(attendee_id);
