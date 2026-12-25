-- Answers that guests send by email, in their own words.

-- The secret address of each guest who may answer by email. The address says
-- whose answer a mail is; the sender and the subject do not, because anybody can
-- write them.
CREATE TABLE reply_addresses (
    attendee_id TEXT PRIMARY KEY REFERENCES attendees(id) ON DELETE CASCADE,
    token       TEXT NOT NULL UNIQUE,
    -- The language model that this guest was told about. Another one must not
    -- read the answers of the guest.
    told_model  TEXT NOT NULL DEFAULT '',
    -- The one question back that a guest gets at most, and when.
    asked       TEXT NOT NULL DEFAULT '',
    asked_at    TEXT,
    created_at  TEXT NOT NULL
);

-- One row for each mail. The columns from sender to entered hold what the guest
-- wrote and what was made of it. They are emptied some days after the answer was
-- dealt with. The row stays with the guest, so that the same mail is not taken
-- for a new answer later.
CREATE TABLE guest_replies (
    id           TEXT PRIMARY KEY,
    event_id     TEXT NOT NULL REFERENCES events(id) ON DELETE CASCADE,
    attendee_id  TEXT NOT NULL REFERENCES attendees(id) ON DELETE CASCADE,
    message_key  TEXT NOT NULL, -- a hash that tells one mail from another
    status       TEXT NOT NULL CHECK(status IN ('new','open','settled','accepted','dismissed')),
    sender       TEXT NOT NULL DEFAULT '', -- only when it is not the guest's own address
    message_id   TEXT NOT NULL DEFAULT '',
    body         TEXT NOT NULL DEFAULT '',
    quoted       TEXT NOT NULL DEFAULT '', -- what looks like earlier mails and signatures
    reading      TEXT NOT NULL DEFAULT '', -- JSON
    entered      TEXT NOT NULL DEFAULT '',
    reasons      TEXT NOT NULL DEFAULT '[]', -- why the host has to look, as codes
    received_at  TEXT NOT NULL,
    mailed_at    TEXT, -- when the guest got an automatic mail about this one
    decided_at   TEXT,
    erased_at    TEXT,
    UNIQUE (attendee_id, message_key)
);

CREATE INDEX idx_guest_replies_event_id ON guest_replies(event_id);
CREATE INDEX idx_guest_replies_new ON guest_replies(received_at) WHERE status = 'new';

-- How far the mailbox was read. The id names the server, the user and the folder.
CREATE TABLE reply_mailboxes (
    id           TEXT PRIMARY KEY,
    uid_validity BIGINT NOT NULL,
    last_uid     BIGINT NOT NULL,
    updated_at   TEXT NOT NULL
);

ALTER TABLE events ADD COLUMN email_replies TEXT NOT NULL DEFAULT 'off';
ALTER TABLE events ADD COLUMN reply_question INTEGER NOT NULL DEFAULT 0;
ALTER TABLE event_series ADD COLUMN email_replies TEXT NOT NULL DEFAULT 'off';
ALTER TABLE event_series ADD COLUMN reply_question INTEGER NOT NULL DEFAULT 0;
