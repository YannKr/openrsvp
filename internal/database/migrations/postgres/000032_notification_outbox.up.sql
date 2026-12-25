-- Every outgoing guest message is stored here in the same transaction as the
-- change that caused it, then sent by a background worker. A row stays
-- 'pending' until the message was accepted, refused for good, or is no longer
-- wanted, so a restart loses nothing. The id is shared with notification_log.
--
-- next_attempt_at is the earliest time (Unix milliseconds) a worker may take
-- the row. Taking a row moves it into the future, which is what makes the row
-- free again if that worker dies.
CREATE TABLE notification_outbox (
    id              TEXT PRIMARY KEY,
    dedupe_key      TEXT NOT NULL UNIQUE,
    event_id        TEXT NOT NULL REFERENCES events(id) ON DELETE CASCADE,
    attendee_id     TEXT REFERENCES attendees(id) ON DELETE SET NULL,
    channel         TEXT NOT NULL CHECK(channel IN ('email','sms')),
    kind            TEXT NOT NULL,
    priority        INTEGER NOT NULL DEFAULT 0,
    recipient       TEXT NOT NULL,
    subject         TEXT NOT NULL,
    payload         TEXT NOT NULL,
    status          TEXT NOT NULL DEFAULT 'pending' CHECK(status IN ('pending','sent','failed','dropped')),
    attempts        INTEGER NOT NULL DEFAULT 0,
    next_attempt_at BIGINT NOT NULL,
    give_up_at      BIGINT NOT NULL,
    claimed_by      TEXT,
    created_at      TEXT NOT NULL
);

CREATE INDEX idx_notification_outbox_due ON notification_outbox(priority, next_attempt_at) WHERE status = 'pending';
CREATE INDEX idx_notification_outbox_event_id ON notification_outbox(event_id);
CREATE INDEX idx_notification_outbox_attendee_id ON notification_outbox(attendee_id);

-- Older versions left a reminder in 'processing' for ever when the server
-- stopped while sending it. Some guests got it and nothing records who, so
-- close it instead of sending it twice.
UPDATE reminders SET status = 'failed' WHERE status = 'processing';

-- The same for single messages: nothing would ever finish them, and the event
-- page would show them as being sent.
UPDATE notification_log SET status = 'failed', error = 'The server stopped while this message was being sent.' WHERE status = 'pending';
