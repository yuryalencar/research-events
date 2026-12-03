-- +goose Up
-- +goose StatementBegin

-- Attribution link shown with "Data from <source>" on Imported events.
ALTER TABLE sources ADD COLUMN url TEXT NOT NULL DEFAULT '';
-- Each Source has its own non-login system user: the actor on every audit entry
-- and created_by of the Events it imports (ADR 0001).
ALTER TABLE sources ADD COLUMN system_user_id BIGINT REFERENCES users(id);

-- A non-null source_id is the "imported" marker; NULL means a Submission.
ALTER TABLE events ADD COLUMN source_id BIGINT REFERENCES sources(id);
CREATE INDEX events_source_id_idx ON events (source_id) WHERE source_id IS NOT NULL;

-- password_hash stays NULL and role is contributor, so this user cannot log in
-- (only admin and moderator can authenticate). .invalid never resolves (RFC 2606).
INSERT INTO users (name, email, role)
VALUES ('se-deadlines importer', 'importer+se-deadlines@system.invalid', 'contributor')
ON CONFLICT (email) DO NOTHING;

UPDATE sources
SET url = 'https://se-deadlines.github.io/',
    system_user_id = (SELECT id FROM users WHERE email = 'importer+se-deadlines@system.invalid')
WHERE key = 'se-deadlines';

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE events DROP COLUMN source_id;
ALTER TABLE sources DROP COLUMN system_user_id;
ALTER TABLE sources DROP COLUMN url;
-- Audit rows reference the user, so they go first (rolling back discards import audit history).
DELETE FROM audit_logs WHERE changed_by_id IN (SELECT id FROM users WHERE email = 'importer+se-deadlines@system.invalid');
DELETE FROM users WHERE email = 'importer+se-deadlines@system.invalid';
-- +goose StatementEnd
