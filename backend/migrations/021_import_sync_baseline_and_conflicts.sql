-- +goose Up
-- +goose StatementBegin

-- synced: the importer-owned field values as the importer last wrote (or saw agree)
-- them, one text value per field plus the coordinates' precision. It is the common
-- ancestor of a three-way merge: a field still equal to it was not touched by a human.
-- NULL (or a missing key) means "unknown", so differences are treated as conflicts.
ALTER TABLE import_records ADD COLUMN synced JSONB;

-- A field changed upstream and by a human since the last sync. The Event keeps the
-- human value; an admin resolves the conflict later. At most one open conflict per
-- Event field, refreshed by every run that still sees it.
CREATE TABLE import_conflicts (
    id              BIGSERIAL    PRIMARY KEY,
    source_id       BIGINT       NOT NULL REFERENCES sources(id),
    event_id        BIGINT       NOT NULL REFERENCES events(id),
    run_id          BIGINT       REFERENCES import_runs(id),
    field           VARCHAR(50)  NOT NULL,
    base_value      TEXT         NOT NULL DEFAULT '',
    current_value   TEXT         NOT NULL DEFAULT '',
    upstream_value  TEXT         NOT NULL DEFAULT '',
    upstream_commit VARCHAR(64)  NOT NULL DEFAULT '',
    resolved_at     TIMESTAMPTZ,
    created_at      TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX idx_import_conflicts_open ON import_conflicts (event_id, field) WHERE resolved_at IS NULL;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS import_conflicts;
ALTER TABLE import_records DROP COLUMN synced;
-- +goose StatementEnd
