-- +goose Up
ALTER TABLE moment_images
    ALTER COLUMN mime_type DROP NOT NULL,
    ALTER COLUMN data DROP NOT NULL,
    ADD COLUMN external_url TEXT;

ALTER TABLE moment_images
    ADD CONSTRAINT moment_images_source_check CHECK (
        (external_url IS NOT NULL AND external_url <> '' AND mime_type IS NULL AND data IS NULL)
        OR
        (external_url IS NULL AND mime_type IS NOT NULL AND data IS NOT NULL)
    );

-- +goose Down
DELETE FROM moment_images WHERE external_url IS NOT NULL;
ALTER TABLE moment_images
    DROP CONSTRAINT moment_images_source_check,
    DROP COLUMN external_url,
    ALTER COLUMN mime_type SET NOT NULL,
    ALTER COLUMN data SET NOT NULL;
