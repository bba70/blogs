package media

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"net/url"
	"regexp"
	"strings"
)

const (
	SourceLocalUpload = "local_upload"
	SourceMomentBlob  = "moment_blob"
	SourceNotionHost  = "notion_hosted"
	SourceGoogleDrive = "google_drive"
	SourceExternal    = "external"

	StrategyMirrorR2     = "mirror_r2"
	StrategyExternalOnly = "external_only"

	// MaxExternalImageSize caps external proxy and R2 mirror fetches at 10 MiB.
	MaxExternalImageSize = 10 << 20
)

var (
	driveFilePathRe = regexp.MustCompile(`^/(?:file/d|d)/([A-Za-z0-9_-]{10,})(?:/|$)`)
	driveFileIDRe   = regexp.MustCompile(`^[A-Za-z0-9_-]{10,}$`)
	momentImageRe   = regexp.MustCompile(`^/api/v1/moments/images/([0-9]+)$`)
)

// ExtractGoogleDriveFileID returns the Drive file ID and optional resourcekey
// from supported Google Drive sharing or direct links.
func ExtractGoogleDriveFileID(u *url.URL) (fileID string, resourceKey string) {
	if u == nil {
		return "", ""
	}
	host := strings.ToLower(u.Hostname())
	q := u.Query()
	resourceKey = strings.TrimSpace(q.Get("resourcekey"))
	switch host {
	case "drive.google.com", "docs.google.com":
		if m := driveFilePathRe.FindStringSubmatch(u.Path); len(m) == 2 {
			return m[1], resourceKey
		}
		if id := q.Get("id"); driveFileIDRe.MatchString(id) &&
			(u.Path == "/open" || u.Path == "/uc" || u.Path == "/thumbnail") {
			return id, resourceKey
		}
	case "drive.usercontent.google.com":
		if id := q.Get("id"); driveFileIDRe.MatchString(id) {
			return id, resourceKey
		}
	}
	return "", ""
}

// IsWhitelistedProxyURL reports whether raw is allowed to traverse the blog's
// whitelisted outbound image proxy. 首版仅允许 Google Drive 取图链接。
func IsWhitelistedProxyURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil {
		return false
	}
	id, _ := ExtractGoogleDriveFileID(u)
	return id != ""
}

// NormalizeGoogleDriveFetchURL converts a Google Drive URL to its upstream image
// endpoint while preserving any resourcekey query parameter.
func NormalizeGoogleDriveFetchURL(raw string) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil {
		return "", false
	}
	id, rk := ExtractGoogleDriveFileID(u)
	if id == "" {
		return "", false
	}
	q := url.Values{}
	q.Set("id", id)
	q.Set("sz", "w1600")
	if rk != "" {
		q.Set("resourcekey", rk)
	}
	return "https://drive.google.com/thumbnail?" + q.Encode(), true
}

// IsNotionTemporaryURL identifies Notion-hosted temporary signed S3 image links
// that expire in ~1 hour and must never be exposed to browsers as fallback direct URLs.
func IsNotionTemporaryURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if strings.HasPrefix(host, "prod-files-secure.s3.") && strings.HasSuffix(host, ".amazonaws.com") {
		return true
	}
	if host == "s3.us-west-2.amazonaws.com" && strings.HasPrefix(u.Path, "/secure.notion-static.com/") {
		return true
	}
	if (host == "www.notion.so" || host == "notion.so" || strings.HasSuffix(host, ".notion.site")) &&
		strings.HasPrefix(u.Path, "/image/") {
		return true
	}
	return false
}

// ClassifySourceURL auto-classifies an image URL into source kind and default
// R2 mirror strategy.
func ClassifySourceURL(raw string) (kind string, defaultStrategy string) {
	trimmed := strings.TrimSpace(raw)
	if _, ok := mediaFileName(trimmed); ok {
		return SourceLocalUpload, StrategyMirrorR2
	}
	if momentImageRe.MatchString(trimmed) {
		return SourceMomentBlob, StrategyMirrorR2
	}
	if IsWhitelistedProxyURL(trimmed) {
		return SourceGoogleDrive, StrategyMirrorR2
	}
	if IsNotionTemporaryURL(trimmed) {
		return SourceNotionHost, StrategyMirrorR2
	}
	return SourceExternal, StrategyExternalOnly
}

// CanDirectFallback reports whether the browser is allowed to attempt direct
// loading of sourceURL after authorized R2/proxy tiers fail.
func CanDirectFallback(sourceURL string) bool {
	trimmed := strings.TrimSpace(sourceURL)
	if trimmed == "" || strings.HasPrefix(trimmed, "/") {
		return false
	}
	u, err := url.Parse(trimmed)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return false
	}
	if IsNotionTemporaryURL(trimmed) {
		return false
	}
	return true
}

// DirectDisplayURL returns a browser-safe direct URL for fallback rendering.
func DirectDisplayURL(sourceURL string) string {
	if !CanDirectFallback(sourceURL) {
		return ""
	}
	if driveURL, ok := NormalizeGoogleDriveFetchURL(sourceURL); ok {
		return driveURL
	}
	return strings.TrimSpace(sourceURL)
}

// SHA256Hex returns the lowercase hexadecimal SHA-256 digest of data.
func SHA256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func randomHex(nBytes int) (string, error) {
	buf := make([]byte, nBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

// ValidateAnyImage validates raw image bytes for proxy / R2 mirroring.
// Supports JPEG, PNG, GIF (full decode) and WebP (RIFF/WEBP header + dimensions).
func ValidateAnyImage(data []byte, maxBytes int) (mimeType, ext string, width, height int, err error) {
	if len(data) == 0 {
		return "", "", 0, 0, ErrInvalidImage
	}
	if maxBytes > 0 && len(data) > maxBytes {
		return "", "", 0, 0, ErrTooLarge
	}

	// WebP fast path (Google Drive thumbnails frequently return image/webp).
	if len(data) >= 30 && string(data[0:4]) == "RIFF" && string(data[8:12]) == "WEBP" {
		w, h, ok := parseWebPDimensions(data)
		if !ok || w <= 0 || h <= 0 || int64(w)*int64(h) > 30_000_000 {
			return "", "", 0, 0, ErrInvalidImage
		}
		return "image/webp", ".webp", w, h, nil
	}

	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > 30_000_000 {
		return "", "", 0, 0, ErrInvalidImage
	}
	var mimeMap = map[string][2]string{
		"jpeg": {"image/jpeg", ".jpg"},
		"png":  {"image/png", ".png"},
		"gif":  {"image/gif", ".gif"},
	}
	info, ok := mimeMap[format]
	if !ok {
		return "", "", 0, 0, ErrInvalidImage
	}
	if _, _, err := image.Decode(bytes.NewReader(data)); err != nil {
		return "", "", 0, 0, ErrInvalidImage
	}
	return info[0], info[1], cfg.Width, cfg.Height, nil
}

func parseWebPDimensions(data []byte) (int, int, bool) {
	if len(data) < 30 {
		return 0, 0, false
	}
	chunk := string(data[12:16])
	switch chunk {
	case "VP8X":
		w := 1 + int(data[24]) | int(data[25])<<8 | int(data[26])<<16
		h := 1 + int(data[27]) | int(data[28])<<8 | int(data[29])<<16
		return w, h, true
	case "VP8 ":
		if len(data) < 30 || data[23] != 0x9d || data[24] != 0x01 || data[25] != 0x2a {
			return 0, 0, false
		}
		w := int(binary.LittleEndian.Uint16(data[26:28]) & 0x3fff)
		h := int(binary.LittleEndian.Uint16(data[28:30]) & 0x3fff)
		return w, h, true
	case "VP8L":
		if len(data) < 25 || data[20] != 0x2f {
			return 0, 0, false
		}
		bits := binary.LittleEndian.Uint32(data[21:25])
		w := int(bits&0x3fff) + 1
		h := int((bits>>14)&0x3fff) + 1
		return w, h, true
	default:
		return 0, 0, false
	}
}
