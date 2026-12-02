package sync

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
)

var (
	ErrUnauthorized = errors.New("authentication required")
	ErrInvalid      = errors.New("invalid sync request")
	ErrConflict     = errors.New("sync request conflicts with an existing task")
	ErrNotFound     = errors.New("sync record not found")
	ErrLease        = errors.New("invalid or expired execution lease")
	ErrUnsafeRetry  = errors.New("result must be reconciled before retry")
)

type Principal struct{ IsOwner bool }
type Job struct {
	ID             string          `json:"id"`
	Kind           string          `json:"kind"`
	Direction      string          `json:"direction"`
	AccountKey     string          `json:"account_key"`
	PostID         *int64          `json:"post_id"`
	SourceKey      string          `json:"source_key"`
	SourceVersion  string          `json:"source_version"`
	OutputMode     string          `json:"output_mode"`
	Engine         string          `json:"engine"`
	Snapshot       json.RawMessage `json:"-"`
	Status         string          `json:"status"`
	IdempotencyKey string          `json:"idempotency_key"`
	ErrorCode      string          `json:"error_code"`
	Result         json.RawMessage `json:"result"`
	CreatedAt      time.Time       `json:"created_at"`
	UpdatedAt      time.Time       `json:"updated_at"`
}
type MediaRef struct {
	URL    string `json:"url"`
	SHA256 string `json:"sha256"`
}
type Snapshot struct {
	Title            string     `json:"title"`
	Markdown         string     `json:"markdown"`
	CoverURL         string     `json:"cover_url"`
	SourceURL        string     `json:"source_url"`
	ConverterVersion string     `json:"converter_version"`
	Media            []MediaRef `json:"media"`
}
type CreateRequest struct {
	Direction      string `json:"direction"`
	PostID         int64  `json:"post_id"`
	SourceURL      string `json:"source_url"`
	SourceVersion  string `json:"source_version"`
	IdempotencyKey string `json:"idempotency_key"`
	OutputMode     string `json:"output_mode"`
	Engine         string `json:"engine"`
}
type Attempt struct {
	ID           string    `json:"id"`
	JobID        string    `json:"job_id"`
	ExecutorID   string    `json:"executor_id"`
	InstanceID   string    `json:"instance_id"`
	Generation   int64     `json:"lease_generation"`
	LeaseUntil   time.Time `json:"lease_until"`
	Phase        string    `json:"phase"`
	WriteStarted bool      `json:"external_write_started"`
	ExternalID   string    `json:"external_id"`
	Sequence     int64     `json:"event_sequence"`
}
type Claim struct {
	Job      Job             `json:"job"`
	Attempt  Attempt         `json:"attempt"`
	Snapshot json.RawMessage `json:"snapshot"`
}
type Worker struct {
	ExecutorID      string   `json:"executor_id"`
	InstanceID      string   `json:"instance_id"`
	AccountKey      string   `json:"account_key"`
	WechatStatus    string   `json:"wechat_status"`
	BrowserStatus   string   `json:"browser_status"`
	ExtensionStatus string   `json:"extension_status"`
	Capabilities    []string `json:"capabilities"`
}
type Event struct {
	Worker
	JobID         string `json:"job_id"`
	Generation    int64  `json:"lease_generation"`
	Sequence      int64  `json:"sequence"`
	Type          string `json:"type"`
	ExternalID    string `json:"external_id"`
	SourceVersion string `json:"source_version"`
}
type Result struct {
	Event
	Status    string   `json:"status"`
	Verified  bool     `json:"verified"`
	ErrorCode string   `json:"error_code"`
	Warnings  []string `json:"warnings"`
}
type Schedule struct {
	Direction       string     `json:"direction"`
	Enabled         bool       `json:"enabled"`
	IntervalHours   int        `json:"interval_hours"`
	ExportScope     string     `json:"export_scope"`
	BootstrapMode   string     `json:"bootstrap_mode"`
	NextRunAt       *time.Time `json:"next_run_at"`
	BaselineAt      *time.Time `json:"baseline_at"`
	LastRunAt       *time.Time `json:"last_run_at"`
	LastError       string     `json:"last_error"`
	ConfirmBaseline bool       `json:"confirm_baseline"`
}

func newID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic("random source unavailable")
	}
	b[6] = b[6]&15 | 64
	b[8] = b[8]&63 | 128
	s := hex.EncodeToString(b[:])
	return s[:8] + "-" + s[8:12] + "-" + s[12:16] + "-" + s[16:20] + "-" + s[20:]
}
func digest(data []byte) string    { sum := sha256.Sum256(data); return hex.EncodeToString(sum[:]) }
func validDirection(s string) bool { return s == "blog_to_wechat" || s == "wechat_to_blog" }
func safeKey(s string) bool {
	if len(s) == 0 || len(s) > 200 {
		return false
	}
	for _, c := range s {
		if c < 33 || c > 126 {
			return false
		}
	}
	return true
}
func sourceKey(raw string) (string, string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host != "mp.weixin.qq.com" || u.User != nil || u.Fragment != "" {
		return "", "", ErrInvalid
	}
	q := u.Query()
	for _, k := range []string{"token", "ticket", "key", "tempkey", "pass_ticket", "preview"} {
		if q.Has(k) {
			return "", "", ErrInvalid
		}
	}
	if strings.HasPrefix(u.Path, "/s/") && len(strings.TrimPrefix(u.Path, "/s/")) > 0 && !strings.Contains(strings.TrimPrefix(u.Path, "/s/"), "/") {
		return "short:" + strings.TrimPrefix(u.Path, "/s/"), u.String(), nil
	}
	mid := q.Get("mid")
	if mid == "" {
		mid = q.Get("appmsgid")
	}
	if u.Path != "/s" || !safeKey(q.Get("__biz")) || !safeKey(mid) || !safeKey(q.Get("idx")) {
		return "", "", ErrInvalid
	}
	return fmt.Sprintf("biz:%s:%s:%s", q.Get("__biz"), mid, q.Get("idx")), u.String(), nil
}
