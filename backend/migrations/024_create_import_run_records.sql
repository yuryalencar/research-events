-- +goose Up
-- +goose StatementBegin

-- One row per upstream record a run has finished (created, held, updated, conflict...).
-- A resumed run reads these rows, replays their outcomes into its report and skips the
-- records, so a crash or rate limit does not force a restart. Records that failed are
-- not stored: a resume tries them again.
CREATE TABLE import_run_records (
    id           BIGSERIAL    PRIMARY KEY,
    run_id       BIGINT       NOT NULL REFERENCES import_runs(id) ON DELETE CASCADE,
    source_key   VARCHAR(500) NOT NULL,
    event_id     BIGINT       REFERENCES events(id),
    outcome      JSONB        NOT NULL,
    completed_at TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    UNIQUE (run_id, source_key)
);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS import_run_records;
-- +goose StatementEnd
