-- +goose Up
-- Keep source and task history without blocking the blog's existing delete API.
ALTER TABLE content_imports DROP CONSTRAINT content_imports_confirmed_post_id_fkey;
ALTER TABLE content_imports ADD CONSTRAINT content_imports_confirmed_post_id_fkey
    FOREIGN KEY(confirmed_post_id) REFERENCES posts(id) ON DELETE SET NULL;
ALTER TABLE sync_links DROP CONSTRAINT sync_links_post_id_fkey;
ALTER TABLE sync_links ALTER COLUMN post_id DROP NOT NULL;
ALTER TABLE sync_links ADD CONSTRAINT sync_links_post_id_fkey
    FOREIGN KEY(post_id) REFERENCES posts(id) ON DELETE SET NULL;
ALTER TABLE sync_candidates DROP CONSTRAINT sync_candidates_post_id_fkey;
ALTER TABLE sync_candidates ADD CONSTRAINT sync_candidates_post_id_fkey
    FOREIGN KEY(post_id) REFERENCES posts(id) ON DELETE SET NULL;

-- +goose Down
-- Preserve nullable tombstones when rolling back; do not recreate deleted posts.
ALTER TABLE content_imports DROP CONSTRAINT content_imports_confirmed_post_id_fkey;
ALTER TABLE content_imports ADD CONSTRAINT content_imports_confirmed_post_id_fkey
    FOREIGN KEY(confirmed_post_id) REFERENCES posts(id);
ALTER TABLE sync_links DROP CONSTRAINT sync_links_post_id_fkey;
ALTER TABLE sync_links ADD CONSTRAINT sync_links_post_id_fkey
    FOREIGN KEY(post_id) REFERENCES posts(id);
ALTER TABLE sync_candidates DROP CONSTRAINT sync_candidates_post_id_fkey;
ALTER TABLE sync_candidates ADD CONSTRAINT sync_candidates_post_id_fkey
    FOREIGN KEY(post_id) REFERENCES posts(id);
