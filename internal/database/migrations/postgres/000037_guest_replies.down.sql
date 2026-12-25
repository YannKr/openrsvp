ALTER TABLE event_series DROP COLUMN email_replies;
ALTER TABLE events DROP COLUMN email_replies;
DROP TABLE reply_mailboxes;
DROP TABLE reply_scores;
DROP TABLE guest_replies;
DROP TABLE reply_addresses;
