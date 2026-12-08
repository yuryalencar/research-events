-- +goose Up
-- +goose StatementBegin

-- A Source is an external dataset Imported events are read from (see GLOSSARY.md).
-- It is a row, not a code constant, so a new Source needs no schema change.
CREATE TABLE sources (
    id         BIGSERIAL    PRIMARY KEY,
    key        VARCHAR(100) NOT NULL UNIQUE,
    name       VARCHAR(255) NOT NULL,
    created_at TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

INSERT INTO sources (key, name) VALUES ('se-deadlines', 'se-deadlines');

-- One row per importer run. The run row is written first, so even a run that
-- dies early leaves a trace. report holds the machine-readable report.
CREATE TABLE import_runs (
    id          BIGSERIAL   PRIMARY KEY,
    source_id   BIGINT      NOT NULL REFERENCES sources(id),
    mode        VARCHAR(20) NOT NULL,
    status      VARCHAR(20) NOT NULL DEFAULT 'running',
    commit_sha  VARCHAR(64) NOT NULL DEFAULT '',
    error       TEXT        NOT NULL DEFAULT '',
    report      JSONB,
    started_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    finished_at TIMESTAMPTZ,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_import_runs_source_started ON import_runs (source_id, started_at DESC);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS import_runs;
DROP TABLE IF EXISTS sources;
-- +goose StatementEnd
