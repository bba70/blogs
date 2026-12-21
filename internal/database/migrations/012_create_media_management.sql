-- +goose Up
CREATE TABLE media_settings (
    singleton BOOLEAN PRIMARY KEY DEFAULT TRUE CHECK (singleton),
    proxy_daily_limit_bytes BIGINT NOT NULL DEFAULT 524288000 CHECK (proxy_daily_limit_bytes >= 0),
    proxy_monthly_limit_bytes BIGINT NOT NULL DEFAULT 10737418240 CHECK (proxy_monthly_limit_bytes >= 0),
    r2_storage_limit_bytes BIGINT NOT NULL DEFAULT 10737418240 CHECK (r2_storage_limit_bytes >= 0),
    cache_max_bytes BIGINT NOT NULL DEFAULT 67108864 CHECK (cache_max_bytes >= 0),
    cache_ttl_seconds INT NOT NULL DEFAULT 900 CHECK (cache_ttl_seconds >= 0),
    retry_max_attempts INT NOT NULL DEFAULT 5 CHECK (retry_max_attempts BETWEEN 1 AND 20),
    retention_days INT NOT NULL DEFAULT 30 CHECK (retention_days BETWEEN 1 AND 3650),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
INSERT INTO media_settings DEFAULT VALUES;

CREATE TABLE media_assets (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    sha256 TEXT NOT NULL UNIQUE,
    mime_type TEXT NOT NULL,
    extension TEXT NOT NULL,
    size_bytes BIGINT NOT NULL CHECK (size_bytes >= 0),
    width INT NOT NULL DEFAULT 0,
    height INT NOT NULL DEFAULT 0,
    storage_backend TEXT NOT NULL CHECK (storage_backend IN ('r2', 'local')),
    object_key TEXT NOT NULL,
    public_token TEXT NOT NULL UNIQUE,
    public_enabled BOOLEAN NOT NULL DEFAULT FALSE,
    public_revoked_at TIMESTAMPTZ,
    purge_pending BOOLEAN NOT NULL DEFAULT FALSE,
    purge_url TEXT NOT NULL DEFAULT '',
    purge_attempts INT NOT NULL DEFAULT 0,
    purge_last_error TEXT NOT NULL DEFAULT '',
    unreferenced_since TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX media_assets_public_token_idx ON media_assets(public_token) WHERE public_enabled = TRUE;
CREATE INDEX media_assets_unreferenced_idx ON media_assets(unreferenced_since) WHERE unreferenced_since IS NOT NULL;
CREATE INDEX media_assets_purge_pending_idx ON media_assets(id) WHERE purge_pending = TRUE;

CREATE TABLE media_references (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    owner_type TEXT NOT NULL CHECK (owner_type IN ('post', 'moment')),
    owner_id BIGINT NOT NULL,
    slot TEXT NOT NULL CHECK (slot IN ('cover', 'body', 'moment_image')),
    source_url TEXT NOT NULL,
    source_kind TEXT NOT NULL CHECK (source_kind IN ('local_upload', 'moment_blob', 'notion_hosted', 'google_drive', 'external')),
    strategy TEXT NOT NULL CHECK (strategy IN ('mirror_r2', 'external_only')),
    strategy_manual BOOLEAN NOT NULL DEFAULT FALSE,
    manual_override BOOLEAN NOT NULL DEFAULT FALSE,
    asset_id BIGINT REFERENCES media_assets(id) ON DELETE SET NULL,
    source_etag TEXT NOT NULL DEFAULT '',
    source_last_modified TEXT NOT NULL DEFAULT '',
    source_checked_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (owner_type, owner_id, slot, source_url)
);
CREATE INDEX media_references_owner_idx ON media_references(owner_type, owner_id);
CREATE INDEX media_references_asset_idx ON media_references(asset_id) WHERE asset_id IS NOT NULL;
CREATE INDEX media_references_source_url_idx ON media_references(source_url);

CREATE TABLE media_mirror_tasks (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    reference_id BIGINT NOT NULL UNIQUE REFERENCES media_references(id) ON DELETE CASCADE,
    source_url TEXT NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('pending', 'running', 'succeeded', 'failed', 'needs_action')),
    attempts INT NOT NULL DEFAULT 0,
    max_attempts INT NOT NULL DEFAULT 5,
    next_retry_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_error TEXT NOT NULL DEFAULT '',
    error_category TEXT NOT NULL DEFAULT '',
    action_hint TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX media_mirror_tasks_poll_idx ON media_mirror_tasks(status, next_retry_at);

CREATE TABLE media_proxy_usage (
    period_kind TEXT NOT NULL CHECK (period_kind IN ('day', 'month')),
    period_key TEXT NOT NULL,
    bytes_used BIGINT NOT NULL DEFAULT 0 CHECK (bytes_used >= 0),
    request_count BIGINT NOT NULL DEFAULT 0 CHECK (request_count >= 0),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (period_kind, period_key)
);

CREATE TABLE media_legacy_aliases (
    legacy_url TEXT PRIMARY KEY,
    asset_id BIGINT NOT NULL REFERENCES media_assets(id) ON DELETE CASCADE,
    local_file_deleted BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX media_legacy_aliases_asset_idx ON media_legacy_aliases(asset_id);

CREATE TABLE media_migration_runs (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    status TEXT NOT NULL CHECK (status IN ('running', 'completed', 'completed_with_errors', 'failed')),
    total_items INT NOT NULL DEFAULT 0,
    migrated_items INT NOT NULL DEFAULT 0,
    cleaned_local_files INT NOT NULL DEFAULT 0,
    failed_items INT NOT NULL DEFAULT 0,
    summary JSONB NOT NULL DEFAULT '{}'::jsonb,
    started_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    finished_at TIMESTAMPTZ
);

-- +goose Down
DROP TABLE media_migration_runs;
DROP TABLE media_legacy_aliases;
DROP TABLE media_proxy_usage;
DROP TABLE media_mirror_tasks;
DROP TABLE media_references;
DROP TABLE media_assets;
DROP TABLE media_settings;
