-- +goose Up
-- +goose StatementBegin

-- "Not found" answers are cached too, so a place the provider cannot resolve is
-- not asked again on every daily run. They expire (see importer) because a
-- provider's data improves; found answers never expire.
ALTER TABLE geocode_cache
    ADD COLUMN status     VARCHAR(20) NOT NULL DEFAULT 'found',
    ADD COLUMN checked_at TIMESTAMPTZ NOT NULL DEFAULT NOW();

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE geocode_cache DROP COLUMN checked_at, DROP COLUMN status;
-- +goose StatementEnd
