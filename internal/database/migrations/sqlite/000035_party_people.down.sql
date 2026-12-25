ALTER TABLE event_questions DROP COLUMN per_person;
ALTER TABLE event_series DROP COLUMN named_guests_enabled;
ALTER TABLE events DROP COLUMN named_guests_enabled;
DROP TABLE party_people;
