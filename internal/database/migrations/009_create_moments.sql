-- +goose Up
CREATE TABLE moment_settings (
    singleton BOOLEAN PRIMARY KEY DEFAULT TRUE CHECK (singleton),
    public BOOLEAN NOT NULL DEFAULT FALSE
);
INSERT INTO moment_settings DEFAULT VALUES;

CREATE TABLE moments (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    body TEXT NOT NULL,
    public BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE moment_images (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    moment_id BIGINT NOT NULL REFERENCES moments(id) ON DELETE CASCADE,
    mime_type TEXT NOT NULL CHECK (mime_type IN ('image/jpeg', 'image/png', 'image/gif')),
    data BYTEA NOT NULL
);
CREATE INDEX moment_images_moment_id_idx ON moment_images(moment_id, id);

-- +goose Down
DROP TABLE moment_images;
DROP TABLE moments;
DROP TABLE moment_settings;
