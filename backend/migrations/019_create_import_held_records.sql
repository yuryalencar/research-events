-- +goose Up
-- +goose StatementBegin

-- A record the importer read but could not publish cleanly (bad date, weak location,
-- invalid website, no usable deadline, online-only...). It is staged here instead of
-- becoming an Event, because an Event needs a real place and real dates and we never
-- invent them (ADR 0001). The raw upstream values are kept as provenance so an admin
-- can see exactly what was wrong; reasons is a JSON array of {code, text}.
CREATE TABLE import_held_records (
    id          BIGSERIAL    PRIMARY KEY,
    source_id   BIGINT       NOT NULL REFERENCES sources(id),
    run_id      BIGINT       REFERENCES import_runs(id),
    name        VARCHAR(255) NOT NULL,
    year        INT          NOT NULL,
    website_url TEXT         NOT NULL DEFAULT '',
    reasons     JSONB        NOT NULL,
    record      JSONB        NOT NULL,
    resolved_at TIMESTAMPTZ,
    created_at  TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    UNIQUE (source_id, name, year, website_url)
);
CREATE INDEX idx_import_held_open ON import_held_records (source_id) WHERE resolved_at IS NULL;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS import_held_records;
-- +goose StatementEnd
