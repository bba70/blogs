package importer

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"time"
)

const MaxUpload = 50 << 20
const MaxMarkdown = 2 << 20

var (
	ErrUnauthorized = errors.New("authentication required")
	ErrInvalid      = errors.New("invalid import file or options")
	ErrExpired      = errors.New("import preview expired")
	ErrNotFound     = errors.New("import preview not found")
	ErrConflict     = errors.New("import conflicts with an existing draft")
	ErrBlocked      = errors.New("resolve blocking errors before import")
)

type Asset struct {
	Path      string `json:"path"`
	SHA256    string `json:"sha256"`
	MediaType string `json:"media_type"`
	Size      int    `json:"size"`
	Content   []byte `json:"-"`
}
type Manifest struct {
	SchemaVersion     int      `json:"schema_version"`
	Title             string   `json:"title"`
	Summary           string   `json:"summary"`
	Tags              []string `json:"tags"`
	CoverPath         string   `json:"cover_path"`
	SourceURL         string   `json:"source_url"`
	SourceKey         string   `json:"source_key"`
	SourceAccount     string   `json:"source_account"`
	SourcePublishedAt string   `json:"source_published_at"`
	ContentSHA256     string   `json:"content_sha256"`
	Assets            []Asset  `json:"assets"`
	ConverterVersion  string   `json:"converter_version"`
	Warnings          []string `json:"warnings"`
	CreatedAt         string   `json:"created_at"`
}
type Preview struct {
	ID             string    `json:"import_id"`
	FileHash       string    `json:"-"`
	FileType       string    `json:"file_type"`
	Version        string    `json:"preview_version"`
	Manifest       Manifest  `json:"manifest"`
	Markdown       string    `json:"markdown"`
	Assets         []Asset   `json:"assets"`
	Warnings       []string  `json:"warnings"`
	BlockingErrors []string  `json:"blocking_errors"`
	SourceTrust    string    `json:"source_trust"`
	Status         string    `json:"status"`
	ExpiresAt      time.Time `json:"expires_at"`
	PostID         *int64    `json:"post_id"`
}
type ConfirmRequest struct {
	PreviewVersion       string   `json:"preview_version"`
	IdempotencyKey       string   `json:"idempotency_key"`
	Title                string   `json:"title"`
	Slug                 string   `json:"slug"`
	Summary              string   `json:"summary"`
	Tags                 []string `json:"tags"`
	AcceptExternalImages bool     `json:"accept_external_images"`
}
type Confirmed struct {
	PostID    int64  `json:"post_id"`
	Slug      string `json:"slug"`
	EditPath  string `json:"edit_path"`
	Duplicate bool   `json:"duplicate"`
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
func hash(data []byte) string { s := sha256.Sum256(data); return hex.EncodeToString(s[:]) }
