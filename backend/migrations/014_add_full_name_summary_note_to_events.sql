-- +goose Up
-- +goose StatementBegin

-- Full name, Summary and Note are optional free text. NOT NULL DEFAULT '' keeps
-- existing rows valid and means "not provided" is the empty string, never NULL.
-- Length limits (summary 280, note 500, full_name 300) are enforced in the
-- service layer, which counts characters rather than bytes.
ALTER TABLE events ADD COLUMN full_name TEXT NOT NULL DEFAULT '';
ALTER TABLE events ADD COLUMN summary   TEXT NOT NULL DEFAULT '';
ALTER TABLE events ADD COLUMN note      TEXT NOT NULL DEFAULT '';

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE events DROP COLUMN note;
ALTER TABLE events DROP COLUMN summary;
ALTER TABLE events DROP COLUMN full_name;
-- +goose StatementEnd
