-- Answers that guests send by email, in their own words.

-- The secret addresses of each guest who may answer by email. The address says
-- whose answer a mail is; the sender and the subject do not, because anybody can
-- write them. There are two for each guest, because "No, thanks" means one thing
-- as the answer to an invitation and another as the answer to a question of the
-- host.
CREATE TABLE reply_addresses (
    attendee_id   TEXT PRIMARY KEY REFERENCES attendees(id) ON DELETE CASCADE,
    answer_token  TEXT NOT NULL UNIQUE, -- in invitations and reminders
    message_token TEXT NOT NULL UNIQUE, -- in every other email
    -- The language model that this guest was told about. Another one must not
    -- read the answers of the guest.
    told_model    TEXT NOT NULL DEFAULT '',
    -- When the guest was told that the host has the message. That happens once.
    noted_at      TEXT,
    created_at    TEXT NOT NULL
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
    is_answer    INTEGER NOT NULL DEFAULT 0, -- 1 for the answer to an invitation or reminder
    status       TEXT NOT NULL CHECK(status IN ('new','open','accepted','dismissed')),
    sender       TEXT NOT NULL DEFAULT '', -- only when it is not the guest's own address
    subject      TEXT NOT NULL DEFAULT '', -- only when the guest changed it
    message_id   TEXT NOT NULL DEFAULT '',
    body         TEXT NOT NULL DEFAULT '',
    quoted       TEXT NOT NULL DEFAULT '', -- what looks like earlier mails and signatures
    reading      TEXT NOT NULL DEFAULT '', -- JSON
    entered      TEXT NOT NULL DEFAULT '',
    reasons      TEXT NOT NULL DEFAULT '[]', -- why the host has to look closely, as JSON
    sent_at      TEXT NOT NULL, -- when the mail arrived in the mailbox
    created_at   TEXT NOT NULL,
    decided_at   TEXT,
    erased_at    TEXT,
    UNIQUE (attendee_id, message_key)
);

CREATE INDEX idx_guest_replies_event_id ON guest_replies(event_id);
CREATE INDEX idx_guest_replies_new ON guest_replies(created_at) WHERE status = 'new';

-- What hosts did with the suggestions, as plain counts for the whole server. They
-- outlive the events and say nothing about anybody.
CREATE TABLE reply_scores (
    reader  TEXT NOT NULL, -- 'built-in' or 'model'
    outcome TEXT NOT NULL, -- 'unchanged', 'completed', 'corrected', 'dismissed' or 'empty'
    count   INTEGER NOT NULL,
    PRIMARY KEY (reader, outcome)
);

-- How far the mailbox was read. The id names the server, the user and the folder.
CREATE TABLE reply_mailboxes (
    id           TEXT PRIMARY KEY,
    uid_validity BIGINT NOT NULL,
    last_uid     BIGINT NOT NULL,
    updated_at   TEXT NOT NULL
);

ALTER TABLE events ADD COLUMN email_replies INTEGER NOT NULL DEFAULT 0;
ALTER TABLE event_series ADD COLUMN email_replies INTEGER NOT NULL DEFAULT 0;
