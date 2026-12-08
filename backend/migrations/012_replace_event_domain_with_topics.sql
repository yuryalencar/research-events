-- +goose Up
-- +goose StatementBegin

-- An Event has one or more Topics (see GLOSSARY.md). The join table replaces the
-- single events.domain string. Deleting an Event or a Topic removes its links.
CREATE TABLE event_topics (
    event_id BIGINT NOT NULL REFERENCES events(id) ON DELETE CASCADE,
    topic_id BIGINT NOT NULL REFERENCES topics(id) ON DELETE CASCADE,
    PRIMARY KEY (event_id, topic_id)
);

-- Filtering by Topic looks events up by topic_id (the PK covers event_id first).
CREATE INDEX event_topics_topic_id_idx ON event_topics (topic_id);

-- Existing events keep working: every computer_science event receives the
-- "Computer Science" Topic seeded in 011_create_topics.sql.
INSERT INTO event_topics (event_id, topic_id)
SELECT e.id, t.id
FROM events e
JOIN topics t ON t.slug = 'computer-science'
WHERE e.domain = 'computer_science';

-- The old domain value no longer exists.
DROP INDEX IF EXISTS events_domain_idx;
ALTER TABLE events DROP COLUMN domain;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

-- Lossy by nature: Events can have several Topics but domain held exactly one,
-- so every event goes back to the only domain that existed before this migration.
ALTER TABLE events ADD COLUMN domain VARCHAR(100) NOT NULL DEFAULT 'computer_science';
ALTER TABLE events ALTER COLUMN domain DROP DEFAULT;
CREATE INDEX events_domain_idx ON events (domain);

DROP TABLE IF EXISTS event_topics;

-- +goose StatementEnd
