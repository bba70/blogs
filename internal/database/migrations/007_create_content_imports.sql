-- +goose Up
CREATE TABLE content_imports (
    id uuid PRIMARY KEY,
    file_hash text NOT NULL,
    preview_version text NOT NULL,
    file_type text NOT NULL CHECK(file_type IN ('md','zip')),
    manifest jsonb NOT NULL,
    markdown text NOT NULL,
    warnings jsonb NOT NULL DEFAULT '[]',
    blocking_errors jsonb NOT NULL DEFAULT '[]',
    source_trust text NOT NULL DEFAULT 'none' CHECK(source_trust IN ('none','declared','verified')),
    status text NOT NULL DEFAULT 'preview' CHECK(status IN ('preview','confirmed')),
    expires_at timestamptz NOT NULL,
    confirmed_post_id bigint REFERENCES posts(id),
    confirmed_version text,
    idempotency_key text UNIQUE,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX content_imports_confirmed_version ON content_imports(confirmed_version) WHERE status='confirmed';
CREATE INDEX content_imports_expiry ON content_imports(expires_at) WHERE status='preview';
CREATE TABLE content_import_assets (
    import_id uuid NOT NULL REFERENCES content_imports(id) ON DELETE CASCADE,
    path text NOT NULL,
    sha256 text NOT NULL,
    media_type text NOT NULL,
    content bytea NOT NULL,
    PRIMARY KEY(import_id,path)
);
-- +goose Down
DROP TABLE content_import_assets,content_imports;
