package odds

import (
	"bet-scanner/internal/models"
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
)

// FilterConfig controls which upcoming matches and markets advance to stats fetching.
type FilterConfig struct {
	Now             time.Time
	MinHours        int
	MaxHours        int
	LeagueWhitelist []string
	LeagueBlacklist []string
	MinOdds         float64
	MaxOdds         float64
	SkipFriendlies  bool
}

// PreFilter filters matches by kickoff window, league lists, and allowed odds range.
func PreFilter(matches []models.MatchWithOdds, cfg FilterConfig) []models.MatchWithOdds {
	now := cfg.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}

	var out []models.MatchWithOdds
	for _, m := range matches {
		if cfg.SkipFriendlies && m.Match.IsFriendly {
			continue
		}
		hoursUntil := m.Match.KickoffTime.Sub(now).Hours()
		if cfg.MinHours > 0 && hoursUntil < float64(cfg.MinHours) {
			continue
		}
		if cfg.MaxHours > 0 && hoursUntil > float64(cfg.MaxHours) {
			continue
		}
		if len(cfg.LeagueWhitelist) > 0 && !containsFold(cfg.LeagueWhitelist, m.Match.League) {
			continue
		}
		if containsFold(cfg.LeagueBlacklist, m.Match.League) {
			continue
		}

		var validMarkets []models.MarketOdds
		for _, mk := range m.Markets {
			if cfg.MinOdds > 0 && mk.Odd < cfg.MinOdds {
				continue
			}
			if cfg.MaxOdds > 0 && mk.Odd > cfg.MaxOdds {
				continue
			}
			validMarkets = append(validMarkets, mk)
		}
		if len(validMarkets) == 0 {
			continue
		}

		cp := m
		cp.Markets = validMarkets
		out = append(out, cp)
	}
	return out
}

func containsFold(list []string, target string) bool {
	return slices.ContainsFunc(list, func(s string) bool {
		return strings.EqualFold(strings.TrimSpace(s), strings.TrimSpace(target))
	})
}

// PoliteClient wraps http.Client with a minimum request interval and retry/backoff.
type PoliteClient struct {
	client      *http.Client
	minInterval time.Duration
	maxRetries  int
	mu          sync.Mutex
	lastReq     time.Time
}

// NewPoliteClient creates a rate-limited, retrying HTTP client.
func NewPoliteClient(timeout, minInterval time.Duration, maxRetries int) *PoliteClient {
	return &PoliteClient{
		client:      &http.Client{Timeout: timeout},
		minInterval: minInterval,
		maxRetries:  maxRetries,
	}
}

// Get performs a rate-limited GET request with exponential backoff on 429/5xx errors.
func (p *PoliteClient) Get(ctx context.Context, url string, headers map[string]string) (*http.Response, error) {
	var lastErr error
	for attempt := 0; attempt <= p.maxRetries; attempt++ {
		if err := p.waitRateLimit(ctx); err != nil {
			return nil, err
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", "bet-scanner/1.0 (read-only)")
		for k, v := range headers {
			req.Header.Set(k, v)
		}

		resp, err := p.client.Do(req)
		if err == nil && resp.StatusCode < 500 && resp.StatusCode != http.StatusTooManyRequests {
			return resp, nil
		}
		if resp != nil {
			_ = resp.Body.Close()
			lastErr = fmt.Errorf("http %d from %s", resp.StatusCode, url)
		} else {
			lastErr = err
		}

		if attempt < p.maxRetries {
			backoff := time.Duration(1<<attempt) * 300 * time.Millisecond
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(backoff):
			}
		}
	}
	return nil, lastErr
}

func (p *PoliteClient) waitRateLimit(ctx context.Context) error {
	if p.minInterval <= 0 {
		return nil
	}
	p.mu.Lock()
	wait := p.minInterval - time.Since(p.lastReq)
	if wait > 0 {
		p.mu.Unlock()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(wait):
		}
		p.mu.Lock()
	}
	p.lastReq = time.Now()
	p.mu.Unlock()
	return nil
}
