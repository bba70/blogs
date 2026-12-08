package sync

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Repository struct{ db *pgxpool.Pool }

func NewRepository(db *pgxpool.Pool) *Repository { return &Repository{db: db} }

const jobColumns = `id,kind,direction,account_key,post_id,source_key,source_version,output_mode,engine,snapshot,status,idempotency_key,error_code,result,created_at,updated_at`

func scanJob(row pgx.Row) (*Job, error) {
	j := new(Job)
	err := row.Scan(&j.ID, &j.Kind, &j.Direction, &j.AccountKey, &j.PostID, &j.SourceKey, &j.SourceVersion, &j.OutputMode, &j.Engine, &j.Snapshot, &j.Status, &j.IdempotencyKey, &j.ErrorCode, &j.Result, &j.CreatedAt, &j.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return j, err
}
func accountLock(ctx context.Context, tx pgx.Tx, account string) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, "sync:"+account)
	return err
}
func (r *Repository) Enqueue(ctx context.Context, j *Job) (*Job, error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if err = accountLock(ctx, tx, j.AccountKey); err != nil {
		return nil, err
	}
	old, err := scanJob(tx.QueryRow(ctx, `SELECT `+jobColumns+` FROM sync_jobs WHERE account_key=$1 AND output_mode=$2 AND idempotency_key=$3`, j.AccountKey, j.OutputMode, j.IdempotencyKey))
	if err == nil {
		if old.SourceVersion != j.SourceVersion || old.SourceKey != j.SourceKey || old.Direction != j.Direction || old.Engine != j.Engine || old.Kind != j.Kind {
			return nil, ErrConflict
		}
		return old, tx.Commit(ctx)
	}
	if !errors.Is(err, ErrNotFound) {
		return nil, err
	}
	old, err = scanJob(tx.QueryRow(ctx, `SELECT `+jobColumns+` FROM sync_jobs WHERE account_key=$1 AND direction=$2 AND source_key=$3 AND source_version=$4 AND output_mode=$5`, j.AccountKey, j.Direction, j.SourceKey, j.SourceVersion, j.OutputMode))
	if err == nil {
		return old, tx.Commit(ctx)
	}
	if !errors.Is(err, ErrNotFound) {
		return nil, err
	}
	if j.Kind == "scan" {
		old, err = scanJob(tx.QueryRow(ctx, `SELECT `+jobColumns+` FROM sync_jobs WHERE account_key=$1 AND direction=$2 AND kind='scan' AND status IN ('queued','waiting_executor','waiting_login','running')`, j.AccountKey, j.Direction))
		if err == nil {
			return old, tx.Commit(ctx)
		}
		if !errors.Is(err, ErrNotFound) {
			return nil, err
		}
	}
	created, err := scanJob(tx.QueryRow(ctx, `INSERT INTO sync_jobs(id,kind,direction,account_key,post_id,source_key,source_version,output_mode,engine,snapshot,idempotency_key) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) RETURNING `+jobColumns, j.ID, j.Kind, j.Direction, j.AccountKey, j.PostID, j.SourceKey, j.SourceVersion, j.OutputMode, j.Engine, j.Snapshot, j.IdempotencyKey))
	if err != nil {
		return nil, err
	}
	return created, tx.Commit(ctx)
}
func (r *Repository) Get(ctx context.Context, id string) (*Job, error) {
	return scanJob(r.db.QueryRow(ctx, `SELECT `+jobColumns+` FROM sync_jobs WHERE id::text=$1`, id))
}
func (r *Repository) List(ctx context.Context, page, perPage int) ([]Job, int64, error) {
	var total int64
	if err := r.db.QueryRow(ctx, `SELECT count(*) FROM sync_jobs`).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := r.db.Query(ctx, `SELECT `+jobColumns+` FROM sync_jobs ORDER BY created_at DESC,id DESC LIMIT $1 OFFSET $2`, perPage, (page-1)*perPage)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	result := []Job{}
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, 0, err
		}
		result = append(result, *j)
	}
	return result, total, rows.Err()
}
func (r *Repository) Heartbeat(ctx context.Context, w Worker) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	capabilities, _ := json.Marshal(w.Capabilities)
	_, err = tx.Exec(ctx, `INSERT INTO sync_executor(executor_id,instance_id,account_key,wechat_status,browser_status,extension_status,capabilities) VALUES($1,$2,$3,$4,$5,$6,$7) ON CONFLICT(executor_id) DO UPDATE SET instance_id=excluded.instance_id,account_key=excluded.account_key,wechat_status=excluded.wechat_status,browser_status=excluded.browser_status,extension_status=excluded.extension_status,capabilities=excluded.capabilities,last_seen_at=now()`, w.ExecutorID, w.InstanceID, w.AccountKey, w.WechatStatus, w.BrowserStatus, w.ExtensionStatus, capabilities)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE sync_attempts SET lease_until=now()+interval '120 seconds',updated_at=now() WHERE executor_id=$1 AND instance_id=$2 AND lease_until>now() AND phase NOT IN ('finished','expired')`, w.ExecutorID, w.InstanceID)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}
func (r *Repository) Status(ctx context.Context, executor string) (map[string]any, error) {
	var instance, account, wechat, browser, extension string
	var seen time.Time
	err := r.db.QueryRow(ctx, `SELECT instance_id,account_key,wechat_status,browser_status,extension_status,last_seen_at FROM sync_executor WHERE executor_id=$1`, executor).Scan(&instance, &account, &wechat, &browser, &extension, &seen)
	if errors.Is(err, pgx.ErrNoRows) {
		return map[string]any{"executor": "offline", "browser": "stopped", "wechat": "checking", "extension": "disconnected"}, nil
	}
	if err != nil {
		return nil, err
	}
	state := "online"
	if time.Since(seen) > 90*time.Second {
		state = "offline"
	}
	return map[string]any{"executor": state, "browser": browser, "wechat": wechat, "extension": extension, "account_key": account, "last_seen_at": seen, "instance_id": instance}, nil
}
func (r *Repository) Claim(ctx context.Context, w Worker) (*Claim, error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if err = accountLock(ctx, tx, w.AccountKey); err != nil {
		return nil, err
	}
	// Expired writes cannot re-enter the ordinary queue. Recover reads only.
	_, err = tx.Exec(ctx, `UPDATE sync_jobs j SET status=CASE WHEN a.external_id<>'' THEN 'saved_unverified' WHEN a.external_write_started THEN 'unknown' ELSE 'queued' END,updated_at=now() FROM sync_attempts a WHERE a.job_id=j.id AND a.phase NOT IN ('finished','expired') AND a.lease_until<=now() AND j.account_key=$1`, w.AccountKey)
	if err != nil {
		return nil, err
	}
	_, err = tx.Exec(ctx, `UPDATE sync_attempts a SET phase='expired',updated_at=now() FROM sync_jobs j WHERE a.job_id=j.id AND j.account_key=$1 AND a.lease_until<=now() AND a.phase NOT IN ('finished','expired')`, w.AccountKey)
	if err != nil {
		return nil, err
	}
	var available bool
	err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM sync_executor WHERE executor_id=$1 AND instance_id=$2 AND account_key=$3 AND browser_status='running' AND wechat_status='ready' AND last_seen_at>now()-interval '90 seconds')`, w.ExecutorID, w.InstanceID, w.AccountKey).Scan(&available)
	if err != nil {
		return nil, err
	}
	if !available {
		return nil, ErrLease
	}
	// One account may execute only one active attempt, including concurrent claim calls.
	err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM sync_attempts a JOIN sync_jobs j ON j.id=a.job_id WHERE j.account_key=$1 AND a.phase NOT IN ('finished','expired'))`, w.AccountKey).Scan(&available)
	if err != nil {
		return nil, err
	}
	if available {
		return nil, tx.Commit(ctx)
	}
	capabilities, _ := json.Marshal(w.Capabilities)
	j, err := scanJob(tx.QueryRow(ctx, `SELECT `+jobColumns+` FROM sync_jobs WHERE account_key=$1 AND status IN ('queued','waiting_executor','waiting_login') AND $2::jsonb ? engine ORDER BY created_at,id FOR UPDATE SKIP LOCKED LIMIT 1`, w.AccountKey, capabilities))
	if errors.Is(err, ErrNotFound) {
		return nil, tx.Commit(ctx)
	}
	if err != nil {
		return nil, err
	}
	a := Attempt{ID: newID(), JobID: j.ID, ExecutorID: w.ExecutorID, InstanceID: w.InstanceID}
	err = tx.QueryRow(ctx, `INSERT INTO sync_attempts(id,job_id,executor_id,instance_id,lease_generation,lease_until) SELECT $1,$2,$3,$4,COALESCE(max(lease_generation),0)+1,now()+interval '120 seconds' FROM sync_attempts WHERE job_id=$2 RETURNING lease_generation,lease_until,phase`, a.ID, a.JobID, a.ExecutorID, a.InstanceID).Scan(&a.Generation, &a.LeaseUntil, &a.Phase)
	if err != nil {
		return nil, err
	}
	_, err = tx.Exec(ctx, `UPDATE sync_jobs SET status='running',updated_at=now() WHERE id=$1`, j.ID)
	if err != nil {
		return nil, err
	}
	j.Status = "running"
	return &Claim{Job: *j, Attempt: a, Snapshot: j.Snapshot}, tx.Commit(ctx)
}

func loadAttempt(ctx context.Context, tx pgx.Tx, id string) (*Attempt, error) {
	a := new(Attempt)
	err := tx.QueryRow(ctx, `SELECT id,job_id,executor_id,instance_id,lease_generation,lease_until,phase,external_write_started,external_id,event_sequence FROM sync_attempts WHERE id::text=$1 FOR UPDATE`, id).Scan(&a.ID, &a.JobID, &a.ExecutorID, &a.InstanceID, &a.Generation, &a.LeaseUntil, &a.Phase, &a.WriteStarted, &a.ExternalID, &a.Sequence)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return a, err
}
func (r *Repository) Apply(ctx context.Context, id string, e Event, result *Result) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	// Claim and event processing use the same lock order to avoid a job/attempt
	// deadlock when a callback races lease-expiry recovery.
	if err = accountLock(ctx, tx, e.AccountKey); err != nil {
		return err
	}
	a, err := loadAttempt(ctx, tx, id)
	if err != nil {
		return err
	}
	j, err := scanJob(tx.QueryRow(ctx, `SELECT `+jobColumns+` FROM sync_jobs WHERE id=$1 FOR UPDATE`, a.JobID))
	if err != nil {
		return err
	}
	if a.ExecutorID != e.ExecutorID || a.InstanceID != e.InstanceID || a.Generation != e.Generation || a.JobID != e.JobID || j.AccountKey != e.AccountKey || e.SourceVersion != j.SourceVersion {
		return ErrLease
	}
	payload, _ := json.Marshal(struct {
		Event  Event
		Result *Result
	}{e, result})
	var previous []byte
	err = tx.QueryRow(ctx, `SELECT payload FROM sync_attempt_events WHERE attempt_id=$1 AND sequence=$2`, id, e.Sequence).Scan(&previous)
	if err == nil {
		if digestJSON(previous) != digestJSON(payload) {
			return ErrConflict
		}
		return tx.Commit(ctx)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if time.Now().After(a.LeaseUntil) || a.Phase == "expired" || a.Phase == "finished" || e.Sequence != a.Sequence+1 {
		return ErrLease
	}
	next, err := transition(*a, *j, e, result)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO sync_attempt_events(attempt_id,sequence,payload) VALUES($1,$2,$3)`, id, e.Sequence, payload)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE sync_attempts SET phase=$2,external_write_started=$3,external_id=$4,event_sequence=$5,updated_at=now() WHERE id=$1`, id, next.Phase, next.WriteStarted, next.ExternalID, e.Sequence)
	if err != nil {
		return err
	}
	if result != nil {
		data, _ := json.Marshal(map[string]any{"external_id": next.ExternalID, "verified": result.Verified, "warnings": result.Warnings})
		_, err = tx.Exec(ctx, `UPDATE sync_jobs SET status=$2,error_code=$3,result=$4,updated_at=now() WHERE id=$1`, j.ID, result.Status, result.ErrorCode, data)
		if err != nil {
			return err
		}
		if result.Status == "succeeded" && j.Kind == "export" && j.OutputMode == "deploy" && j.PostID != nil {
			_, err = tx.Exec(ctx, `INSERT INTO sync_links(account_key,post_id,origin,wechat_draft_id,last_export_version) VALUES($1,$2,'blog',$3,$4) ON CONFLICT(account_key,post_id) DO UPDATE SET wechat_draft_id=excluded.wechat_draft_id,last_export_version=excluded.last_export_version,updated_at=now()`, j.AccountKey, *j.PostID, next.ExternalID, j.SourceVersion)
			if err != nil {
				return err
			}
		}
	}
	return tx.Commit(ctx)
}

// PostgreSQL jsonb normalizes formatting and key ordering; compare canonical JSON.
func digestJSON(data []byte) string {
	var value any
	_ = json.Unmarshal(data, &value)
	canonical, _ := json.Marshal(value)
	return digest(canonical)
}

func (r *Repository) Retry(ctx context.Context, id string) (*Job, error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	j, err := scanJob(tx.QueryRow(ctx, `SELECT `+jobColumns+` FROM sync_jobs WHERE id::text=$1 FOR UPDATE`, id))
	if err != nil {
		return nil, err
	}
	var written bool
	if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM sync_attempts WHERE job_id=$1 AND external_write_started)`, j.ID).Scan(&written); err != nil {
		return nil, err
	}
	if written || j.Status != "failed" {
		return nil, ErrUnsafeRetry
	}
	_, err = tx.Exec(ctx, `UPDATE sync_jobs SET status='queued',error_code='',updated_at=now() WHERE id=$1`, j.ID)
	if err != nil {
		return nil, err
	}
	j.Status = "queued"
	j.ErrorCode = ""
	return j, tx.Commit(ctx)
}
