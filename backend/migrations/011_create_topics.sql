-- +goose Up
-- +goose StatementBegin

-- Topics are the admin-managed research areas an Event belongs to (see
-- GLOSSARY.md). They replace the old single events.domain string. slug is the
-- stable key used by the API; name is the label shown in the UI.
CREATE TABLE topics (
    id         BIGSERIAL    PRIMARY KEY,
    slug       VARCHAR(100) NOT NULL UNIQUE,
    name       VARCHAR(255) NOT NULL,
    created_at TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

-- Seed: "Computer Science" receives the former computer_science domain events;
-- "Software Engineering" is what the se-deadlines Source will declare.
INSERT INTO topics (slug, name) VALUES
    ('computer-science', 'Computer Science'),
    ('software-engineering', 'Software Engineering');

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS topics;
-- +goose StatementEnd
