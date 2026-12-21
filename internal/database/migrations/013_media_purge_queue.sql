-- +goose Up
-- An asset can be republished and revoked again before the first purge succeeds.
-- Keep all revoked URLs, even if the underlying asset is recycled.
CREATE TABLE media_purge_queue (
    url TEXT PRIMARY KEY,
    asset_id BIGINT NOT NULL,
    last_attempt TIMESTAMPTZ
);
INSERT INTO media_purge_queue(url, asset_id)
SELECT purge_url, id FROM media_assets WHERE purge_pending AND purge_url <> '';

-- +goose Down
DROP TABLE media_purge_queue;
