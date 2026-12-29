package config

import (
	"testing"
)

func TestLoadMediaConfigValidation(t *testing.T) {
	const jwtSecret = "0123456789abcdef0123456789abcdef"

	t.Run("defaults when optional vars empty", func(t *testing.T) {
		for _, k := range []string{
			"R2_ENDPOINT", "R2_BUCKET", "R2_ACCESS_KEY_ID", "R2_SECRET_ACCESS_KEY",
			"R2_PUBLIC_BASE_URL", "CF_ZONE_ID", "CF_API_TOKEN", "MEDIA_PROXY_URL",
			"MEDIA_CACHE_MAX_BYTES", "MEDIA_CACHE_TTL_SECONDS", "MEDIA_SIGNING_SECRET",
		} {
			t.Setenv(k, "")
		}
		cfg, err := loadMediaConfig(jwtSecret)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if cfg.R2Configured() {
			t.Fatal("expected R2Configured=false")
		}
		if cfg.CacheMaxBytes != 64<<20 || cfg.CacheTTLSeconds != 900 || cfg.PrivateTokenTTLSeconds != 300 {
			t.Fatalf("unexpected defaults: %+v", cfg)
		}
		if len(cfg.SigningSecret) < MinJWTSecretLen || cfg.SigningSecret == jwtSecret {
			t.Fatalf("expected derived signing secret independent from jwtSecret")
		}
	})

	t.Run("rejects partial R2 configuration", func(t *testing.T) {
		t.Setenv("R2_ENDPOINT", "https://acct.r2.cloudflarestorage.com")
		t.Setenv("R2_BUCKET", "blogs")
		t.Setenv("R2_ACCESS_KEY_ID", "")
		t.Setenv("R2_SECRET_ACCESS_KEY", "")
		if _, err := loadMediaConfig(jwtSecret); err == nil {
			t.Fatal("expected error for partial R2 config")
		}
	})

	t.Run("accepts complete R2 and socks5 proxy", func(t *testing.T) {
		t.Setenv("R2_ENDPOINT", "https://acct.r2.cloudflarestorage.com")
		t.Setenv("R2_BUCKET", "blogs")
		t.Setenv("R2_ACCESS_KEY_ID", "key")
		t.Setenv("R2_SECRET_ACCESS_KEY", "secret")
		t.Setenv("MEDIA_PROXY_URL", "socks5://127.0.0.1:10808")
		cfg, err := loadMediaConfig(jwtSecret)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !cfg.R2Configured() || cfg.ProxyURL != "socks5://127.0.0.1:10808" {
			t.Fatalf("unexpected cfg: %+v", cfg)
		}
	})

	t.Run("rejects invalid proxy scheme and short signing secret", func(t *testing.T) {
		t.Setenv("MEDIA_PROXY_URL", "ftp://127.0.0.1:21")
		if _, err := loadMediaConfig(jwtSecret); err == nil {
			t.Fatal("expected error for unsupported proxy scheme")
		}
		t.Setenv("MEDIA_PROXY_URL", "")
		t.Setenv("MEDIA_SIGNING_SECRET", "too-short")
		if _, err := loadMediaConfig(jwtSecret); err == nil {
			t.Fatal("expected error for short signing secret")
		}
	})
}
