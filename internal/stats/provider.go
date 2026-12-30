package stats

import (
	"bet-scanner/internal/models"
	"bet-scanner/internal/storage"
	"context"
	"time"
)

// StatsProvider retrieves recent team stats and player availability.
type StatsProvider interface {
	FetchTeamStats(ctx context.Context, sport models.Sport, teamName string, kickoff time.Time) (models.TeamStats, error)
}

// AvailabilityProvider fetches live injuries/suspensions and confirmed lineups on-demand
// so injury data is never 3 days old even when baseline team stats are cached for 72h.
type AvailabilityProvider interface {
	FetchAvailability(ctx context.Context, sport models.Sport, teamName string, kickoff time.Time) ([]models.PlayerStatus, bool, error)
}

// CachedProvider wraps a StatsProvider with SQLite caching and team name resolution.
type CachedProvider struct {
	inner    StatsProvider
	avail    AvailabilityProvider
	repo     *storage.Repository
	resolver *TeamResolver
	ttl      time.Duration
}

// NewCachedProvider creates a SQLite-backed stats provider.
func NewCachedProvider(inner StatsProvider, repo *storage.Repository, resolver *TeamResolver, ttl time.Duration) *CachedProvider {
	ap, _ := inner.(AvailabilityProvider)
	return &CachedProvider{
		inner:    inner,
		avail:    ap,
		repo:     repo,
		resolver: resolver,
		ttl:      ttl,
	}
}

func (c *CachedProvider) FetchTeamStats(ctx context.Context, sport models.Sport, teamName string, kickoff time.Time) (models.TeamStats, error) {
	resolved := teamName
	if c.resolver != nil {
		resolved = c.resolver.Resolve(sport, teamName)
	}

	if c.repo != nil {
		if cached, hit, err := c.repo.GetTeamStats(ctx, resolved, sport, c.ttl); err == nil && hit {
			// Always refresh injuries & confirmed lineups on-demand so injury data is never 3 days old.
			if c.avail != nil {
				if players, lineupReady, availErr := c.avail.FetchAvailability(ctx, sport, resolved, kickoff); availErr == nil {
					cached.Players = players
					cached.LineupReady = lineupReady
					cached.UpdatedAt = time.Now().UTC()
				}
			}
			return cached, nil
		}
	}

	stats, err := c.inner.FetchTeamStats(ctx, sport, resolved, kickoff)
	if err != nil {
		return models.TeamStats{}, err
	}
	if stats.UpdatedAt.IsZero() {
		stats.UpdatedAt = time.Now().UTC()
	}

	if c.repo != nil {
		_ = c.repo.SetTeamStats(ctx, stats)
	}
	return stats, nil
}

// EnforceFreshness downgrades PLAY to WATCH/SKIP if either team's data exceeds maxAgeHours.
func EnforceFreshness(home, away models.TeamStats, maxAgeHours float64, now time.Time) (stale bool, reason string) {
	if home.IsStale(now, maxAgeHours) || away.IsStale(now, maxAgeHours) {
		return true, "team stats exceed max_data_age_hours freshness guard"
	}
	return false, ""
}
