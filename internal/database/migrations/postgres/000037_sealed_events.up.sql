-- Sealed events: browsers lock what is private, and this server keeps it without
-- being able to read it. They have tables of their own, so that nothing made for
-- ordinary events (mail, webhooks, exports, previews) ever comes across one.
--
-- id is a hash of keys, so that a link names the keys that belong to it. The host
-- chooses to leave title, date, time zone and deadline readable. keys holds public
-- keys. rev is the time of the last change. details, vault, both locks, reply and guest_copy are
-- ciphertext. docs/SEALED.md describes the formats.
CREATE TABLE sealed_events (
    id              TEXT PRIMARY KEY,
    organizer_id    TEXT NOT NULL REFERENCES organizers(id) ON DELETE CASCADE,
    title           TEXT NOT NULL,
    event_date      TEXT NOT NULL,
    timezone        TEXT NOT NULL,
    rsvp_deadline   TEXT,
    retention_days  INTEGER NOT NULL,
    cancelled       INTEGER NOT NULL DEFAULT 0,
    keys            TEXT NOT NULL,
    details         TEXT NOT NULL,
    rev             BIGINT NOT NULL,
    vault           TEXT NOT NULL,
    passphrase_lock TEXT NOT NULL,
    recovery_lock   TEXT NOT NULL,
    created_at      TEXT NOT NULL,
    updated_at      TEXT NOT NULL
);

CREATE INDEX idx_sealed_events_organizer_id ON sealed_events(organizer_id);

-- One row for each answer. There are no times on purpose: a stolen copy of the
-- database should not tell when somebody answered. edit_hash is the SHA-256 of
-- the token that lets the guest change the answer.
CREATE TABLE sealed_replies (
    event_id   TEXT NOT NULL REFERENCES sealed_events(id) ON DELETE CASCADE,
    slot       TEXT NOT NULL,
    seq        INTEGER NOT NULL,
    reply      TEXT NOT NULL,
    guest_copy TEXT NOT NULL,
    edit_hash  TEXT NOT NULL,
    PRIMARY KEY (event_id, slot)
);
