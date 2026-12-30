package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLoadConfigAndEnvOverrides(t *testing.T) {
	dir := t.TempDir()
	yamlFile := filepath.Join(dir, "config.yaml")
	err := os.WriteFile(yamlFile, []byte(`
sportybet:
  region: gh
  base_url: https://www.sportybet.com/api/gh
http:
  timeout_seconds: 15
cache:
  ttl_minutes: 45
database:
  sqlite_path: /tmp/test.db
`), 0600)
	if err != nil {
		t.Fatal(err)
	}

	t.Setenv("FOOTBALL_API_KEY", "test-fb-key")
	t.Setenv("SQLITE_DB_PATH", "/tmp/override.db")

	cfg, err := Load(yamlFile, "")
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}

	if cfg.SportyBet.Region != "gh" {
		t.Fatalf("region = %q, want gh", cfg.SportyBet.Region)
	}
	if cfg.APIs.FootballAPIKey != "test-fb-key" {
		t.Fatalf("football key = %q, want test-fb-key", cfg.APIs.FootballAPIKey)
	}
	if cfg.Database.SQLitePath != "/tmp/override.db" {
		t.Fatalf("sqlite_path = %q, want /tmp/override.db", cfg.Database.SQLitePath)
	}
	if cfg.Timeout() != 15*time.Second {
		t.Fatalf("Timeout = %v, want 15s", cfg.Timeout())
	}
	if cfg.CacheTTL() != 45*time.Minute {
		t.Fatalf("CacheTTL = %v, want 45m", cfg.CacheTTL())
	}
}
