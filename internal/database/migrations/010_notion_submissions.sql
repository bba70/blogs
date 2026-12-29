-- +goose Up
CREATE TABLE notion_submissions (
    page_id uuid NOT NULL,
    revision bigint NOT NULL CHECK (revision > 0),
    title text NOT NULL,
    status text NOT NULL CHECK (status IN ('pending','failed','done')),
    detail text NOT NULL DEFAULT '',
    post_id bigint REFERENCES posts(id) ON DELETE SET NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (page_id, revision)
);
CREATE INDEX notion_submissions_recent ON notion_submissions(updated_at DESC);

-- +goose Down
DROP TABLE notion_submissions;
