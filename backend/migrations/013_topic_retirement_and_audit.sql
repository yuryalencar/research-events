-- +goose Up
-- +goose StatementBegin

-- Retiring a Topic keeps it on existing Events but stops it being chosen for new
-- ones, so it is a nullable timestamp rather than a delete.
ALTER TABLE topics ADD COLUMN retired_at TIMESTAMPTZ;

-- Topic names are unique regardless of case ("Security" vs "security").
CREATE UNIQUE INDEX topics_name_lower_key ON topics (LOWER(name));

-- Topic changes are audited like every other state change.
ALTER TABLE audit_logs DROP CONSTRAINT audit_logs_entity_type_check;
ALTER TABLE audit_logs ADD CONSTRAINT audit_logs_entity_type_check
    CHECK (entity_type IN ('event', 'deadline', 'user', 'topic'));

ALTER TABLE audit_logs DROP CONSTRAINT audit_logs_action_check;
ALTER TABLE audit_logs ADD CONSTRAINT audit_logs_action_check CHECK (action IN (
    'created', 'updated', 'approved', 'rejected',
    'deadline_added', 'deadline_superseded', 'unlocked',
    'batch_deadlines_added', 'deadline_cancelled',
    'role_changed', 'password_changed', 'retired'
));
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE audit_logs DROP CONSTRAINT audit_logs_action_check;
ALTER TABLE audit_logs ADD CONSTRAINT audit_logs_action_check CHECK (action IN (
    'created', 'updated', 'approved', 'rejected',
    'deadline_added', 'deadline_superseded', 'unlocked',
    'batch_deadlines_added', 'deadline_cancelled',
    'role_changed', 'password_changed'
));
ALTER TABLE audit_logs DROP CONSTRAINT audit_logs_entity_type_check;
ALTER TABLE audit_logs ADD CONSTRAINT audit_logs_entity_type_check
    CHECK (entity_type IN ('event', 'deadline', 'user'));
DROP INDEX topics_name_lower_key;
ALTER TABLE topics DROP COLUMN retired_at;
-- +goose StatementEnd
