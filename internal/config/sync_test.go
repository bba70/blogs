package config

import (
	"strings"
	"testing"
)

func TestSyncConfigRequiresSeparateCredentialAndPrivateListener(t *testing.T) {
	t.Setenv("SYNC_ENABLED", "true")
	t.Setenv("SYNC_WORKER_CREDENTIAL", strings.Repeat("s", 32))
	t.Setenv("SYNC_ACCOUNT_KEY", "gh_fixture")
	t.Setenv("SYNC_EXECUTOR_ID", "primary")
	for _, listen := range []string{"0.0.0.0:8081", ":8081", "8.8.8.8:8081", "127.0.0.1:0", "localhost:8081"} {
		t.Setenv("SYNC_LISTEN", listen)
		if _, err := loadSyncConfig(); err == nil {
			t.Fatalf("public or ambiguous bind %q accepted", listen)
		}
	}
	for _, listen := range []string{"127.0.0.1:8081", "172.30.0.2:8081", "[::1]:8081"} {
		t.Setenv("SYNC_LISTEN", listen)
		if _, err := loadSyncConfig(); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("SYNC_WORKER_CREDENTIAL", "")
	if _, err := loadSyncConfig(); err == nil {
		t.Fatal("missing worker secret accepted")
	}
	t.Setenv("SYNC_ENABLED", "false")
	if _, err := loadSyncConfig(); err != nil {
		t.Fatal("disabled sync changed existing startup")
	}
}
