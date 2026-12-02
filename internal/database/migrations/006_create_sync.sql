-- +goose Up
CREATE TABLE sync_jobs (
    id uuid PRIMARY KEY,
    kind text NOT NULL CHECK (kind IN ('export','import','scan','reconcile')),
    direction text NOT NULL CHECK (direction IN ('blog_to_wechat','wechat_to_blog')),
    account_key text NOT NULL,
    post_id bigint REFERENCES posts(id) ON DELETE SET NULL,
    source_key text NOT NULL,
    source_version text NOT NULL,
    output_mode text NOT NULL CHECK (output_mode IN ('debug','deploy')),
    engine text NOT NULL CHECK (engine IN ('web_editor','extension')),
    snapshot jsonb NOT NULL,
    status text NOT NULL DEFAULT 'queued' CHECK (status IN ('queued','waiting_executor','waiting_login','running','succeeded','failed','unknown','saved_unverified','needs_attention','artifact_ready')),
    idempotency_key text NOT NULL,
    error_code text NOT NULL DEFAULT '',
    result jsonb NOT NULL DEFAULT '{}',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (account_key, output_mode, idempotency_key),
    UNIQUE (account_key, direction, source_key, source_version, output_mode)
);
CREATE INDEX sync_jobs_queue ON sync_jobs(created_at) WHERE status IN ('queued','waiting_executor','waiting_login');
CREATE UNIQUE INDEX sync_one_scan ON sync_jobs(account_key,direction) WHERE kind='scan' AND status IN ('queued','waiting_executor','waiting_login','running');
CREATE TABLE sync_attempts (
    id uuid PRIMARY KEY,
    job_id uuid NOT NULL REFERENCES sync_jobs(id),
    executor_id text NOT NULL,
    instance_id text NOT NULL,
    lease_generation bigint NOT NULL CHECK (lease_generation > 0),
    lease_until timestamptz NOT NULL,
    phase text NOT NULL DEFAULT 'claimed' CHECK (phase IN ('claimed','started','write_intent','external_saved','verified','finished','expired')),
    external_write_started boolean NOT NULL DEFAULT false,
    external_id text NOT NULL DEFAULT '',
    event_sequence bigint NOT NULL DEFAULT 0,
    result jsonb NOT NULL DEFAULT '{}',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE(job_id, lease_generation)
);
CREATE UNIQUE INDEX sync_one_attempt ON sync_attempts(job_id) WHERE phase NOT IN ('finished','expired');
CREATE TABLE sync_attempt_events (
    attempt_id uuid NOT NULL REFERENCES sync_attempts(id),
    sequence bigint NOT NULL CHECK (sequence>0),
    payload jsonb NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY(attempt_id,sequence)
);
CREATE TABLE sync_links (
    id bigserial PRIMARY KEY,
    account_key text NOT NULL,
    post_id bigint NOT NULL REFERENCES posts(id),
    wechat_source_key text,
    source_url text NOT NULL DEFAULT '',
    wechat_draft_id text,
    last_export_version text NOT NULL DEFAULT '',
    import_content_hash text NOT NULL DEFAULT '',
    origin text NOT NULL CHECK (origin IN ('blog','wechat','declared')),
    export_enabled boolean NOT NULL DEFAULT false,
    excluded boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE(account_key,post_id),
    UNIQUE(account_key,wechat_source_key)
);
CREATE TABLE sync_schedules (
    direction text PRIMARY KEY CHECK (direction IN ('blog_to_wechat','wechat_to_blog')),
    enabled boolean NOT NULL DEFAULT false,
    interval_hours int NOT NULL DEFAULT 3 CHECK (interval_hours BETWEEN 1 AND 24),
    next_run_at timestamptz,
    baseline_at timestamptz,
    scope_since timestamptz,
    bootstrap_mode text NOT NULL DEFAULT 'from_now' CHECK (bootstrap_mode IN ('from_now','history')),
    export_scope text NOT NULL DEFAULT 'selected_posts' CHECK (export_scope IN ('selected_posts','new_published_articles')),
    last_scan_completed_at timestamptz,
    last_run_at timestamptz,
    last_error text NOT NULL DEFAULT '',
    updated_at timestamptz NOT NULL DEFAULT now()
);
INSERT INTO sync_schedules(direction) VALUES ('blog_to_wechat'),('wechat_to_blog');
CREATE TABLE sync_candidates (
    account_key text NOT NULL,
    source_key text NOT NULL,
    source_url text NOT NULL,
    title text NOT NULL,
    source_published_at timestamptz,
    discovered_at timestamptz NOT NULL DEFAULT now(),
    scan_id uuid NOT NULL REFERENCES sync_jobs(id),
    post_id bigint REFERENCES posts(id),
    needs_confirmation boolean NOT NULL DEFAULT false,
    PRIMARY KEY(account_key,source_key)
);
CREATE TABLE sync_executor (
    executor_id text PRIMARY KEY,
    instance_id text NOT NULL,
    account_key text NOT NULL,
    wechat_status text NOT NULL,
    browser_status text NOT NULL,
    extension_status text NOT NULL,
    capabilities jsonb NOT NULL,
    last_seen_at timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE sync_executor, sync_candidates, sync_schedules, sync_links, sync_attempt_events, sync_attempts, sync_jobs;
