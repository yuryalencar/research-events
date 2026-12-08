-- +goose Up
-- +goose StatementBegin

-- Events imported before migration 021 have no sync baseline, so every difference
-- would look like a conflict. Seed the baseline from the values they hold now,
-- assuming nobody has edited them yet. The text formats match sync.go exactly
-- (RFC 3339 UTC timestamps, "%.6f,%.6f" coordinates). Precision is left out, which
-- means "unknown": any geocode may replace untouched coordinates.
UPDATE import_records ir
SET synced = jsonb_build_object(
        'name', e.name,
        'full_name', e.full_name,
        'note', e.note,
        'website_url', e.website_url,
        'city', e.city,
        'country', e.country,
        'start_date', to_char(e.start_date AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"'),
        'end_date', to_char(e.end_date AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"'),
        'coordinates', to_char(e.latitude, 'FM990.000000') || ',' || to_char(e.longitude, 'FM990.000000')
    ),
    updated_at = NOW()
FROM events e
WHERE e.id = ir.event_id AND ir.synced IS NULL;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
-- The seeded baselines are indistinguishable from real ones; nothing to undo.
SELECT 1;
-- +goose StatementEnd
