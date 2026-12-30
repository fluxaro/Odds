package stats

import (
	"bet-scanner/internal/models"
	"context"
	"sync"

	"golang.org/x/sync/errgroup"
)

// MatchStatsPair holds fetched stats for both sides of a match.
type MatchStatsPair struct {
	Match models.MatchWithOdds
	Home  models.TeamStats
	Away  models.TeamStats
}

// Fetcher runs a bounded concurrent worker pool to fetch stats for shortlisted matches.
type Fetcher struct {
	football   StatsProvider
	basketball StatsProvider
	maxWorkers int
}

// NewFetcher creates a concurrent stats fetcher with a bounded worker limit.
func NewFetcher(football, basketball StatsProvider, maxWorkers int) *Fetcher {
	if maxWorkers <= 0 {
		maxWorkers = 5
	}
	return &Fetcher{
		football:   football,
		basketball: basketball,
		maxWorkers: maxWorkers,
	}
}

// FetchAll fetches Home and Away stats for every match in parallel using errgroup.
func (f *Fetcher) FetchAll(ctx context.Context, matches []models.MatchWithOdds) ([]MatchStatsPair, error) {
	results := make([]MatchStatsPair, len(matches))
	var mu sync.Mutex

	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(f.maxWorkers)

	for i, m := range matches {
		idx, match := i, m
		g.Go(func() error {
			prov := f.football
			if match.Match.Sport == models.SportBasketball {
				prov = f.basketball
			}

			var home, away models.TeamStats
			var homeErr, awayErr error
			var wg sync.WaitGroup
			wg.Add(2)
			go func() {
				defer wg.Done()
				home, homeErr = prov.FetchTeamStats(gctx, match.Match.Sport, match.Match.HomeTeam, match.Match.KickoffTime)
			}()
			go func() {
				defer wg.Done()
				away, awayErr = prov.FetchTeamStats(gctx, match.Match.Sport, match.Match.AwayTeam, match.Match.KickoffTime)
			}()
			wg.Wait()

			if homeErr != nil {
				return homeErr
			}
			if awayErr != nil {
				return awayErr
			}

			mu.Lock()
			results[idx] = MatchStatsPair{Match: match, Home: home, Away: away}
			mu.Unlock()
			return nil
		})
	}

	if err := g.Wait(); err != nil {
		return nil, err
	}
	return results, nil
}
