package config

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Config holds application-level configuration.
type Config struct {
	SportyBet SportyBetConfig `yaml:"sportybet"`
	APIs      APIsConfig      `yaml:"apis"`
	HTTP      HTTPConfig      `yaml:"http"`
	Cache     CacheConfig     `yaml:"cache"`
	Sync      SyncConfig      `yaml:"sync"`
	Database  DatabaseConfig  `yaml:"database"`
}

type SyncConfig struct {
	IntervalHours   int   `yaml:"interval_hours"`
	Season          int   `yaml:"season"`
	FootballLeagues []int `yaml:"football_leagues"`
}

type SportyBetConfig struct {
	Region  string `yaml:"region"`
	BaseURL string `yaml:"base_url"`
}

type APIsConfig struct {
	FootballAPIKey    string `yaml:"football_api_key"`
	BasketballAPIKey  string `yaml:"basketball_api_key"`
	FootballBaseURL   string `yaml:"football_base_url"`
	BasketballBaseURL string `yaml:"basketball_base_url"`
}

type HTTPConfig struct {
	TimeoutSeconds int `yaml:"timeout_seconds"`
	RateLimitMs    int `yaml:"rate_limit_ms"`
	MaxRetries     int `yaml:"max_retries"`
}

type CacheConfig struct {
	TTLMinutes int `yaml:"ttl_minutes"`
}

type DatabaseConfig struct {
	SQLitePath string `yaml:"sqlite_path"`
}

// Timeout returns the configured HTTP timeout as a time.Duration.
func (c Config) Timeout() time.Duration {
	if c.HTTP.TimeoutSeconds <= 0 {
		return 10 * time.Second
	}
	return time.Duration(c.HTTP.TimeoutSeconds) * time.Second
}

// CacheTTL returns the configured cache TTL as a time.Duration.
func (c Config) CacheTTL() time.Duration {
	if c.Cache.TTLMinutes <= 0 {
		return 72 * time.Hour
	}
	return time.Duration(c.Cache.TTLMinutes) * time.Minute
}

// SyncInterval returns the configured team-sync interval (default 72 hours).
func (c Config) SyncInterval() time.Duration {
	if c.Sync.IntervalHours <= 0 {
		return 72 * time.Hour
	}
	return time.Duration(c.Sync.IntervalHours) * time.Hour
}

// Load reads config from yamlPath (optional if empty), loads .env if present, and applies env overrides.
func Load(yamlPath, envPath string) (Config, error) {
	cfg := Config{
		SportyBet: SportyBetConfig{
			Region:  "ng",
			BaseURL: "https://www.sportybet.com/api/ng",
		},
		APIs: APIsConfig{
			FootballBaseURL:   "https://v3.football.api-sports.io",
			BasketballBaseURL: "https://v1.basketball.api-sports.io",
		},
		HTTP: HTTPConfig{
			TimeoutSeconds: 10,
			RateLimitMs:    400,
			MaxRetries:     2,
		},
		Cache: CacheConfig{
			TTLMinutes: 30,
		},
		Database: DatabaseConfig{
			SQLitePath: "./bet_scanner.db",
		},
	}

	if yamlPath != "" {
		data, err := os.ReadFile(yamlPath)
		if err != nil {
			return Config{}, fmt.Errorf("read config %s: %w", yamlPath, err)
		}
		if err := yaml.Unmarshal(data, &cfg); err != nil {
			return Config{}, fmt.Errorf("parse config %s: %w", yamlPath, err)
		}
	}

	if envPath != "" {
		_ = loadDotEnv(envPath)
	}

	applyEnv(&cfg)
	return cfg, nil
}

func applyEnv(cfg *Config) {
	if v := os.Getenv("SPORTYBET_REGION"); v != "" {
		cfg.SportyBet.Region = v
	}
	if v := os.Getenv("SPORTYBET_BASE_URL"); v != "" {
		cfg.SportyBet.BaseURL = v
	}
	if v := os.Getenv("FOOTBALL_API_KEY"); v != "" {
		cfg.APIs.FootballAPIKey = v
	}
	if v := os.Getenv("BASKETBALL_API_KEY"); v != "" {
		cfg.APIs.BasketballAPIKey = v
	}
	if v := os.Getenv("API_SPORTS_KEY"); v != "" {
		if cfg.APIs.FootballAPIKey == "" {
			cfg.APIs.FootballAPIKey = v
		}
		if cfg.APIs.BasketballAPIKey == "" {
			cfg.APIs.BasketballAPIKey = v
		}
	}
	if v := os.Getenv("HTTP_TIMEOUT_SECONDS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.HTTP.TimeoutSeconds = n
		}
	}
	if v := os.Getenv("CACHE_TTL_MINUTES"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.Cache.TTLMinutes = n
		}
	}
	if v := os.Getenv("SQLITE_DB_PATH"); v != "" {
		cfg.Database.SQLitePath = v
	}
}

func loadDotEnv(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.Trim(strings.TrimSpace(v), `"'`)
		if os.Getenv(k) == "" {
			_ = os.Setenv(k, v)
		}
	}
	return sc.Err()
}
