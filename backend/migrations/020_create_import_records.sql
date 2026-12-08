-- +goose Up
-- +goose StatementBegin

-- Provenance: one row per Event the importer created (or recognised), linking it to
-- the upstream row it came from. It lets a later run find "its" Event even after an
-- admin renamed it or changed its website, and it never changes the Event itself.
--   source_key        the Source's stable identity for the row
--   checksum          sha256 of the upstream payload as first imported (original payload)
--   upstream_commit   the Source commit that payload came from
--   last_synced_at    when importer-owned fields were last written (sync tickets update it)
--   last_seen_at      when a run last saw the row upstream
--   state             active | missing | invalid | needs_review (only active is written so far)
CREATE TABLE import_records (
    id               BIGSERIAL    PRIMARY KEY,
    source_id        BIGINT       NOT NULL REFERENCES sources(id),
    source_key       VARCHAR(500) NOT NULL,
    event_id         BIGINT       NOT NULL REFERENCES events(id),
    checksum         VARCHAR(64)  NOT NULL,
    upstream_commit  VARCHAR(64)  NOT NULL DEFAULT '',
    state            VARCHAR(20)  NOT NULL DEFAULT 'active',
    first_imported_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_synced_at   TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    last_seen_at     TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    created_at       TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at       TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    UNIQUE (source_id, source_key),
    UNIQUE (event_id)
);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS import_records;
-- +goose StatementEnd
