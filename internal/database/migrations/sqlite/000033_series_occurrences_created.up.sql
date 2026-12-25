-- How many occurrences a series has created so far. Counting its events does
-- not work: they are deleted when their retention period is over, and a series
-- with a maximum number of occurrences then went on for ever.
ALTER TABLE event_series ADD COLUMN occurrences_created INTEGER NOT NULL DEFAULT 0;

UPDATE event_series SET occurrences_created =
    (SELECT COUNT(*) FROM events WHERE events.series_id = event_series.id);
UPDATE event_series SET occurrences_created =
    (SELECT MAX(series_index) FROM events WHERE events.series_id = event_series.id)
WHERE occurrences_created <
    (SELECT MAX(series_index) FROM events WHERE events.series_id = event_series.id);
