package stats

import (
	"bet-scanner/internal/models"
	"bet-scanner/internal/storage"
	"context"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"
)

// TeamSyncer periodically (every 72 hours / 3 days) syncs all teams, standings,
// and baseline match stats for configured football leagues into SQLite.
// Injuries and lineups are intentionally NOT cached for 72h; they are fetched on-demand.
type TeamSyncer struct {
	repo     *storage.Repository
	fbClient *FootballAPIClient
	leagues  []int
	season   int
	interval time.Duration
}

// NewTeamSyncer creates a 72-hour league & team stats syncer.
func NewTeamSyncer(repo *storage.Repository, fbClient *FootballAPIClient, leagues []int, season int, interval time.Duration) *TeamSyncer {
	if interval <= 0 {
		interval = 72 * time.Hour
	}
	if season <= 0 {
		season = time.Now().Year()
	}
	return &TeamSyncer{
		repo:     repo,
		fbClient: fbClient,
		leagues:  leagues,
		season:   season,
		interval: interval,
	}
}

// StartBackground runs an initial sync if the last sync is missing or older than interval,
// then ticks every 72 hours until ctx is cancelled.
func (s *TeamSyncer) StartBackground(ctx context.Context) {
	lastSync, _, ok, err := s.repo.GetLastSyncRun(ctx, models.SportFootball)
	if err != nil || !ok || time.Since(lastSync) >= s.interval {
		if count, syncErr := s.SyncNow(ctx); syncErr != nil {
			log.Printf("background team-sync error: %v", syncErr)
		} else {
			log.Printf("background team-sync completed: %d teams updated", count)
		}
	}

	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if count, syncErr := s.SyncNow(ctx); syncErr != nil {
				log.Printf("scheduled 72h team-sync error: %v", syncErr)
			} else {
				log.Printf("scheduled 72h team-sync completed: %d teams updated", count)
			}
		}
	}
}

// SyncNow fetches standings and baseline team stats for all configured leagues and stores them in SQLite.
func (s *TeamSyncer) SyncNow(ctx context.Context) (int, error) {
	if len(s.leagues) == 0 {
		return 0, fmt.Errorf("no football leagues configured for sync")
	}

	totalSynced := 0
	for _, leagueID := range s.leagues {
		n, err := s.syncLeague(ctx, leagueID)
		if err != nil {
			return totalSynced, fmt.Errorf("sync league %d: %w", leagueID, err)
		}
		totalSynced += n
	}

	if err := s.repo.RecordSyncRun(ctx, models.SportFootball, s.leagues, totalSynced); err != nil {
		return totalSynced, err
	}
	return totalSynced, nil
}

func (s *TeamSyncer) syncLeague(ctx context.Context, leagueID int) (int, error) {
	if s.fbClient == nil || s.fbClient.apiKey == "" {
		return s.syncDemoLeague(ctx, leagueID)
	}

	endpoint := fmt.Sprintf("%s/standings?league=%d&season=%d", s.fbClient.baseURL, leagueID, s.season)
	var payload struct {
		Response []struct {
			League struct {
				Standings [][]struct {
					Rank int `json:"rank"`
					Team struct {
						ID   int    `json:"id"`
						Name string `json:"name"`
					} `json:"team"`
					Points    int    `json:"points"`
					GoalsDiff int    `json:"goalsDiff"`
					Form      string `json:"form"`
					All       struct {
						Played int `json:"played"`
						Goals  struct {
							For     int `json:"for"`
							Against int `json:"against"`
						} `json:"goals"`
					} `json:"all"`
					Home struct {
						Played int `json:"played"`
						Goals  struct {
							For int `json:"for"`
						} `json:"goals"`
					} `json:"home"`
					Away struct {
						Played int `json:"played"`
						Goals  struct {
							For int `json:"for"`
						} `json:"goals"`
					} `json:"away"`
				} `json:"standings"`
			} `json:"league"`
		} `json:"response"`
	}
	if err := s.fbClient.getJSON(ctx, endpoint, &payload); err != nil {
		return 0, err
	}

	now := time.Now().UTC()
	count := 0
	for _, respItem := range payload.Response {
		for _, table := range respItem.League.Standings {
			for _, row := range table {
				played := max(1, row.All.Played)
				homePlayed := max(1, row.Home.Played)
				awayPlayed := max(1, row.Away.Played)

				scoringAvg := float64(row.All.Goals.For) / float64(played)
				concedingAvg := float64(row.All.Goals.Against) / float64(played)

				// Store standing row
				_ = s.repo.UpsertStanding(ctx, storage.StandingRecord{
					LeagueID:  leagueID,
					TeamName:  row.Team.Name,
					Sport:     models.SportFootball,
					Rank:      row.Rank,
					Points:    row.Points,
					Played:    row.All.Played,
					GoalDiff:  row.GoalsDiff,
					Form:      row.Form,
					UpdatedAt: now,
				})

				// Store baseline TeamStats (without injuries/lineups, which stay on-demand)
				ts := models.TeamStats{
					TeamName:       row.Team.Name,
					Sport:          models.SportFootball,
					MatchesPlayed:  row.All.Played,
					RecentForm:     row.Form,
					ScoringAvg:     scoringAvg,
					ConcedingAvg:   concedingAvg,
					HomeScoringAvg: float64(row.Home.Goals.For) / float64(homePlayed),
					AwayScoringAvg: float64(row.Away.Goals.For) / float64(awayPlayed),
					BTTSRate:       estimateRate(scoringAvg, concedingAvg, 0.55),
					Over25Rate:     estimateRate(scoringAvg+concedingAvg, 2.5, 0.55),
					RestDays:       4,
					UpdatedAt:      now,
				}
				if err := s.repo.SetTeamStats(ctx, ts); err == nil {
					count++
				}
			}
		}
	}
	return count, nil
}

func (s *TeamSyncer) syncDemoLeague(ctx context.Context, leagueID int) (int, error) {
	now := time.Now().UTC()
	teams := demoLeagueTeams(leagueID)
	for i, name := range teams {
		ts := demoFootballStats(name, time.Time{})
		ts.UpdatedAt = now
		_ = s.repo.UpsertStanding(ctx, storage.StandingRecord{
			LeagueID:  leagueID,
			TeamName:  name,
			Sport:     models.SportFootball,
			Rank:      i + 1,
			Points:    60 - i*3,
			Played:    25,
			GoalDiff:  20 - i*4,
			Form:      ts.RecentForm,
			UpdatedAt: now,
		})
		if err := s.repo.SetTeamStats(ctx, ts); err != nil {
			return i, err
		}
	}
	return len(teams), nil
}

func demoLeagueTeams(leagueID int) []string {
	switch leagueID {
	case 39:
		return []string{"Arsenal", "Liverpool", "Manchester City", "Chelsea", "Fulham", "Ipswich Town"}
	case 61:
		return []string{"Paris Saint-Germain", "Monaco", "Lyon"}
	default:
		return []string{fmt.Sprintf("League%d Team A", leagueID), fmt.Sprintf("League%d Team B", leagueID)}
	}
}

func estimateRate(val, ref, base float64) float64 {
	if val <= 0 || ref <= 0 {
		return base
	}
	r := base * (val / ref)
	if r < 0.25 {
		return 0.25
	}
	if r > 0.85 {
		return 0.85
	}
	return r
}

// Unused import guard for net/http if needed in future sync extensions.
var _ = http.StatusOK
var _ = strings.TrimSpace
