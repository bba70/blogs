package config

import (
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
)

type SyncConfig struct {
	Enabled          bool
	Listen           string
	WorkerCredential string
	ExecutorID       string
	AccountKey       string
}

func loadSyncConfig() (SyncConfig, error) {
	cfg := SyncConfig{Listen: envStr("SYNC_LISTEN", "127.0.0.1:8081"), WorkerCredential: os.Getenv("SYNC_WORKER_CREDENTIAL"), ExecutorID: envStr("SYNC_EXECUTOR_ID", "primary"), AccountKey: os.Getenv("SYNC_ACCOUNT_KEY")}
	var err error
	if raw := os.Getenv("SYNC_ENABLED"); raw != "" {
		cfg.Enabled, err = strconv.ParseBool(raw)
		if err != nil {
			return cfg, fmt.Errorf("SYNC_ENABLED must be true or false")
		}
	}
	if !cfg.Enabled {
		return cfg, nil
	}
	if len(cfg.WorkerCredential) < 32 {
		return cfg, fmt.Errorf("SYNC_WORKER_CREDENTIAL must be at least 32 bytes")
	}
	for _, value := range []string{cfg.ExecutorID, cfg.AccountKey} {
		if len(value) == 0 || len(value) > 200 || strings.ContainsAny(value, "\r\n\t ") {
			return cfg, fmt.Errorf("SYNC_EXECUTOR_ID and SYNC_ACCOUNT_KEY are required stable identifiers")
		}
	}
	host, port, err := net.SplitHostPort(cfg.Listen)
	if err != nil {
		return cfg, fmt.Errorf("SYNC_LISTEN must be an explicit private IP and port")
	}
	ip := net.ParseIP(host)
	p, err := strconv.Atoi(port)
	if err != nil || p < 1 || p > 65535 || ip == nil || (!ip.IsLoopback() && !ip.IsPrivate()) {
		return cfg, fmt.Errorf("SYNC_LISTEN must bind a private or loopback IP")
	}
	return cfg, nil
}
