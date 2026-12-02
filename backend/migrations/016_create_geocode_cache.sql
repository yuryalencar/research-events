-- +goose Up
-- +goose StatementBegin

-- Geocode cache, keyed by the normalised place (lower-cased "city, region, country").
-- It lets repeated importer runs skip the geocoding provider, which keeps us inside
-- its usage policy. Only answers are cached; transient failures never are.
CREATE TABLE geocode_cache (
    id         BIGSERIAL        PRIMARY KEY,
    place_key  VARCHAR(500)     NOT NULL UNIQUE,
    city       VARCHAR(255)     NOT NULL DEFAULT '',
    region     VARCHAR(255)     NOT NULL DEFAULT '',
    country    VARCHAR(255)     NOT NULL DEFAULT '',
    latitude   DOUBLE PRECISION NOT NULL,
    longitude  DOUBLE PRECISION NOT NULL,
    precision  VARCHAR(20)      NOT NULL,
    provider   VARCHAR(50)      NOT NULL,
    created_at TIMESTAMPTZ      NOT NULL DEFAULT NOW()
);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS geocode_cache;
-- +goose StatementEnd
