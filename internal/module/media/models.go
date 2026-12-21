package media

import (
	"encoding/json"
	"time"
)

type Settings struct {
	ProxyDailyLimitBytes   int64     `json:"proxy_daily_limit_bytes"`
	ProxyMonthlyLimitBytes int64     `json:"proxy_monthly_limit_bytes"`
	R2StorageLimitBytes    int64     `json:"r2_storage_limit_bytes"`
	CacheMaxBytes          int64     `json:"cache_max_bytes"`
	CacheTTLSeconds        int       `json:"cache_ttl_seconds"`
	RetryMaxAttempts       int       `json:"retry_max_attempts"`
	RetentionDays          int       `json:"retention_days"`
	UpdatedAt              time.Time `json:"updated_at"`
}

type Asset struct {
	ID                int64      `json:"id"`
	SHA256            string     `json:"sha256"`
	MIMEType          string     `json:"mime_type"`
	Extension         string     `json:"extension"`
	SizeBytes         int64      `json:"size_bytes"`
	Width             int        `json:"width"`
	Height            int        `json:"height"`
	StorageBackend    string     `json:"storage_backend"`
	ObjectKey         string     `json:"object_key"`
	PublicToken       string     `json:"public_token"`
	PublicEnabled     bool       `json:"public_enabled"`
	PublicRevokedAt   *time.Time `json:"public_revoked_at,omitempty"`
	PurgePending      bool       `json:"purge_pending"`
	PurgeURL          string     `json:"purge_url,omitempty"`
	PurgeAttempts     int        `json:"purge_attempts"`
	PurgeLastError    string     `json:"purge_last_error,omitempty"`
	UnreferencedSince *time.Time `json:"unreferenced_since,omitempty"`
	CreatedAt         time.Time  `json:"created_at"`
	UpdatedAt         time.Time  `json:"updated_at"`
}

type Reference struct {
	ID                 int64      `json:"id"`
	OwnerType          string     `json:"owner_type"`
	OwnerID            int64      `json:"owner_id"`
	Slot               string     `json:"slot"`
	SourceURL          string     `json:"source_url"`
	SourceKind         string     `json:"source_kind"`
	Strategy           string     `json:"strategy"`
	StrategyManual     bool       `json:"strategy_manual"`
	ManualOverride     bool       `json:"manual_override"`
	AssetID            *int64     `json:"asset_id,omitempty"`
	SourceETag         string     `json:"source_etag,omitempty"`
	SourceLastModified string     `json:"source_last_modified,omitempty"`
	SourceCheckedAt    *time.Time `json:"source_checked_at,omitempty"`
	CreatedAt          time.Time  `json:"created_at"`
	UpdatedAt          time.Time  `json:"updated_at"`
}

type MirrorTask struct {
	ID            int64     `json:"id"`
	ReferenceID   int64     `json:"reference_id"`
	SourceURL     string    `json:"source_url"`
	Status        string    `json:"status"`
	Attempts      int       `json:"attempts"`
	MaxAttempts   int       `json:"max_attempts"`
	NextRetryAt   time.Time `json:"next_retry_at"`
	LastError     string    `json:"last_error,omitempty"`
	ErrorCategory string    `json:"error_category,omitempty"`
	ActionHint    string    `json:"action_hint,omitempty"`
	OwnerType     string    `json:"owner_type,omitempty"`
	OwnerID       int64     `json:"owner_id,omitempty"`
	OwnerTitle    string    `json:"owner_title,omitempty"`
	OwnerSlug     string    `json:"owner_slug,omitempty"`
	Slot          string    `json:"slot,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

type ProxyUsageSnapshot struct {
	DailyBytesUsed    int64  `json:"daily_bytes_used"`
	DailyRequests     int64  `json:"daily_requests"`
	DailyLimitBytes   int64  `json:"daily_limit_bytes"`
	DailyExceeded     bool   `json:"daily_exceeded"`
	MonthlyBytesUsed  int64  `json:"monthly_bytes_used"`
	MonthlyRequests   int64  `json:"monthly_requests"`
	MonthlyLimitBytes int64  `json:"monthly_limit_bytes"`
	MonthlyExceeded   bool   `json:"monthly_exceeded"`
	DailyPeriodKey    string `json:"daily_period_key"`
	MonthlyPeriodKey  string `json:"monthly_period_key"`
}

func (u ProxyUsageSnapshot) Exhausted() bool {
	return u.DailyExceeded || u.MonthlyExceeded
}

type ReferenceItem struct {
	ID             int64  `json:"id"`
	OwnerType      string `json:"owner_type"`
	OwnerID        int64  `json:"owner_id"`
	OwnerTitle     string `json:"owner_title"`
	OwnerSlug      string `json:"owner_slug,omitempty"`
	OwnerKind      string `json:"owner_kind,omitempty"`
	OwnerStatus    string `json:"owner_status,omitempty"`
	OwnerPublic    bool   `json:"owner_public"`
	Slot           string `json:"slot"`
	SourceURL      string `json:"source_url"`
	SourceKind     string `json:"source_kind"`
	Strategy       string `json:"strategy"`
	StrategyManual bool   `json:"strategy_manual"`
	ManualOverride bool   `json:"manual_override"`
	AssetID        *int64 `json:"asset_id,omitempty"`
	TaskStatus     string `json:"task_status,omitempty"`
	TaskError      string `json:"task_error,omitempty"`
}

type AssetView struct {
	Asset
	PreviewURL     string          `json:"preview_url"`
	PublicURL      string          `json:"public_url,omitempty"`
	TotalRefCount  int             `json:"total_ref_count"`
	PublicRefCount int             `json:"public_ref_count"`
	DaysUntilPurge *int            `json:"days_until_purge,omitempty"`
	References     []ReferenceItem `json:"references"`
}

type AdminAlert struct {
	Level   string `json:"level"` // info, warning, error
	Code    string `json:"code"`
	Message string `json:"message"`
}

type Overview struct {
	ManualOnly         bool               `json:"manual_only"`
	R2Configured       bool               `json:"r2_configured"`
	ProxyConfigured    bool               `json:"proxy_configured"`
	CFPurgeConfigured  bool               `json:"cf_purge_configured"`
	R2UsedBytes        int64              `json:"r2_used_bytes"`
	LocalUsedBytes     int64              `json:"local_used_bytes"`
	AssetCount         int                `json:"asset_count"`
	RecyclingCount     int                `json:"recycling_count"`
	ReferenceCount     int                `json:"reference_count"`
	PendingTaskCount   int                `json:"pending_task_count"`
	FailedTaskCount    int                `json:"failed_task_count"`
	CacheUsedBytes     int64              `json:"cache_used_bytes"`
	CacheMaxBytes      int64              `json:"cache_max_bytes"`
	CacheItemCount     int                `json:"cache_item_count"`
	ProxyUsage         ProxyUsageSnapshot `json:"proxy_usage"`
	Settings           Settings           `json:"settings"`
	Alerts             []AdminAlert       `json:"alerts"`
	LatestMigrationRun *MigrationRun      `json:"latest_migration_run,omitempty"`
}

type ReplaceImpactSummary struct {
	Articles int `json:"articles"`
	Essays   int `json:"essays"`
	Drafts   int `json:"drafts"`
	Moments  int `json:"moments"`
	Total    int `json:"total"`
}

type ReplacePreview struct {
	AssetID      int64                `json:"asset_id"`
	ManifestHash string               `json:"manifest_hash"`
	Counts       ReplaceImpactSummary `json:"counts"`
	Items        []ReferenceItem      `json:"items"`
}

type MigrationItemResult struct {
	SourceType   string `json:"source_type"`
	SourceURL    string `json:"source_url"`
	Status       string `json:"status"` // migrated, skipped, failed
	LocalCleaned bool   `json:"local_cleaned"`
	Detail       string `json:"detail,omitempty"`
}

type MigrationRun struct {
	ID                int64           `json:"id"`
	Status            string          `json:"status"`
	TotalItems        int             `json:"total_items"`
	MigratedItems     int             `json:"migrated_items"`
	CleanedLocalFiles int             `json:"cleaned_local_files"`
	FailedItems       int             `json:"failed_items"`
	Summary           json.RawMessage `json:"summary"`
	StartedAt         time.Time       `json:"started_at"`
	FinishedAt        *time.Time      `json:"finished_at,omitempty"`
}

type DeliveryTier struct {
	Kind string `json:"kind"` // r2, proxy, local, direct
	URL  string `json:"url"`
}

type ResolveItem struct {
	SourceURL  string         `json:"source_url"`
	Authorized bool           `json:"authorized"`
	Status     string         `json:"status"` // ok, unauthorized, not_found
	Public     bool           `json:"public"`
	Tiers      []DeliveryTier `json:"tiers"`
}

type ResolveRequest struct {
	OwnerType string   `json:"owner_type"` // post, moment, preview
	OwnerID   int64    `json:"owner_id"`
	OwnerSlug string   `json:"owner_slug"`
	URLs      []string `json:"urls"`
}

type ResolveResponse struct {
	Items []ResolveItem `json:"items"`
}

type OwnerSlotURL struct {
	Slot      string
	SourceURL string
}

type ContentOwnerInfo struct {
	Exists   bool
	OwnerID  int64
	IsPublic bool
}
