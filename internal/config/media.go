package config

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/url"
	"os"
	"strings"
)

// MediaConfig holds optional R2 object storage, outbound proxy, CDN purge,
// memory cache and temporary-URL signing settings for the media module.
type MediaConfig struct {
	ManualOnly        bool
	LocalCredentials  func() (string, string, error)
	R2Endpoint        string
	R2Bucket          string
	R2AccessKeyID     string
	R2SecretAccessKey string
	R2Region          string
	R2PublicBaseURL   string

	CFZoneID         string
	CFAPIToken       string
	SitePublicOrigin string

	ProxyURL string

	CacheMaxBytes          int64
	CacheTTLSeconds        int
	PrivateTokenTTLSeconds int
	SigningSecret          string
}

func (m MediaConfig) R2Configured() bool {
	return m.R2Endpoint != "" && m.R2Bucket != "" && m.R2AccessKeyID != "" && m.R2SecretAccessKey != ""
}

func loadMediaConfig(jwtSecret string) (MediaConfig, error) {
	cfg := MediaConfig{
		R2Endpoint:             strings.TrimRight(strings.TrimSpace(os.Getenv("R2_ENDPOINT")), "/"),
		R2Bucket:               strings.TrimSpace(os.Getenv("R2_BUCKET")),
		R2AccessKeyID:          strings.TrimSpace(os.Getenv("R2_ACCESS_KEY_ID")),
		R2SecretAccessKey:      strings.TrimSpace(os.Getenv("R2_SECRET_ACCESS_KEY")),
		R2Region:               envStr("R2_REGION", "auto"),
		R2PublicBaseURL:        strings.TrimRight(strings.TrimSpace(os.Getenv("R2_PUBLIC_BASE_URL")), "/"),
		CFZoneID:               strings.TrimSpace(os.Getenv("CF_ZONE_ID")),
		CFAPIToken:             strings.TrimSpace(os.Getenv("CF_API_TOKEN")),
		SitePublicOrigin:       strings.TrimRight(strings.TrimSpace(os.Getenv("SITE_PUBLIC_ORIGIN")), "/"),
		ProxyURL:               strings.TrimSpace(os.Getenv("MEDIA_PROXY_URL")),
		CacheMaxBytes:          int64(envInt("MEDIA_CACHE_MAX_BYTES", 64<<20)),
		CacheTTLSeconds:        envInt("MEDIA_CACHE_TTL_SECONDS", 900),
		PrivateTokenTTLSeconds: envInt("MEDIA_PRIVATE_TOKEN_TTL_SECONDS", 300),
		SigningSecret:          strings.TrimSpace(os.Getenv("MEDIA_SIGNING_SECRET")),
	}

	r2Parts := []string{cfg.R2Endpoint, cfg.R2Bucket, cfg.R2AccessKeyID, cfg.R2SecretAccessKey}
	present := 0
	for _, part := range r2Parts {
		if part != "" {
			present++
		}
	}
	if present > 0 && present < len(r2Parts) {
		return MediaConfig{}, fmt.Errorf("R2_ENDPOINT, R2_BUCKET, R2_ACCESS_KEY_ID and R2_SECRET_ACCESS_KEY must all be set together")
	}
	if cfg.R2Endpoint != "" {
		u, err := url.Parse(cfg.R2Endpoint)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return MediaConfig{}, fmt.Errorf("R2_ENDPOINT must be a valid http or https URL")
		}
	}
	if cfg.R2PublicBaseURL != "" {
		u, err := url.Parse(cfg.R2PublicBaseURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return MediaConfig{}, fmt.Errorf("R2_PUBLIC_BASE_URL must be a valid http or https URL")
		}
	}
	if cfg.ProxyURL != "" {
		u, err := url.Parse(cfg.ProxyURL)
		if err != nil || u.Host == "" {
			return MediaConfig{}, fmt.Errorf("MEDIA_PROXY_URL must be a valid proxy URL")
		}
		scheme := strings.ToLower(u.Scheme)
		if scheme != "http" && scheme != "https" && scheme != "socks5" && scheme != "socks5h" {
			return MediaConfig{}, fmt.Errorf("MEDIA_PROXY_URL scheme must be http, https, socks5 or socks5h")
		}
	}
	if (cfg.CFZoneID == "") != (cfg.CFAPIToken == "") {
		return MediaConfig{}, fmt.Errorf("CF_ZONE_ID and CF_API_TOKEN must be configured together")
	}
	if cfg.CacheMaxBytes < 0 {
		return MediaConfig{}, fmt.Errorf("MEDIA_CACHE_MAX_BYTES must not be negative")
	}
	if cfg.CacheTTLSeconds < 0 {
		return MediaConfig{}, fmt.Errorf("MEDIA_CACHE_TTL_SECONDS must not be negative")
	}
	if cfg.PrivateTokenTTLSeconds <= 0 {
		cfg.PrivateTokenTTLSeconds = 300
	}
	if cfg.SigningSecret == "" {
		cfg.SigningSecret = mediaSigningSecret(jwtSecret)
	} else if len(cfg.SigningSecret) < MinJWTSecretLen {
		return MediaConfig{}, fmt.Errorf("MEDIA_SIGNING_SECRET must be at least %d bytes", MinJWTSecretLen)
	}
	return cfg, nil
}

func mediaSigningSecret(jwtSecret string) string {
	mac := hmac.New(sha256.New, []byte(jwtSecret))
	_, _ = mac.Write([]byte("blogs-media-private-token-v1"))
	return hex.EncodeToString(mac.Sum(nil))
}
