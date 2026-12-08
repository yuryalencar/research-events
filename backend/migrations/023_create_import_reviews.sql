-- +goose Up
-- +goose StatementBegin

-- An imported Event that waits for an admin because it may be the same conference as
-- another Event. The Event itself is created `pending` (ADR 0001) and never merged.
--   kind              duplicate  the other Event is a manual Submission (or otherwise not
--                                linked to this Source's identity)
--                     url_change the other Event came from this Source under another
--                                website: a rename, or a different conference
--   event_id          the pending imported Event
--   related_event_id  the existing Event it looks like
-- A url_change is applied only when an admin approves it (importer.ApproveMatch).
CREATE TABLE import_reviews (
    id               BIGSERIAL    PRIMARY KEY,
    source_id        BIGINT       NOT NULL REFERENCES sources(id),
    event_id         BIGINT       NOT NULL REFERENCES events(id),
    related_event_id BIGINT       NOT NULL REFERENCES events(id),
    run_id           BIGINT       REFERENCES import_runs(id),
    kind             VARCHAR(20)  NOT NULL CHECK (kind IN ('duplicate', 'url_change')),
    reason           TEXT         NOT NULL DEFAULT '',
    resolved_at      TIMESTAMPTZ,
    resolved_by_id   BIGINT       REFERENCES users(id),
    created_at       TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at       TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX idx_import_reviews_open ON import_reviews (event_id) WHERE resolved_at IS NULL;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS import_reviews;
-- +goose StatementEnd
