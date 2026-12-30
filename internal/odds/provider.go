package odds

import (
	"bet-scanner/internal/models"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"time"
)

// OddsProvider fetches upcoming matches with normalized SportyBet markets.
type OddsProvider interface {
	FetchUpcoming(ctx context.Context, sport models.Sport, windowHours int) ([]models.MatchWithOdds, error)
}

// MockProvider loads upcoming matches from a JSON fixture for offline testing.
type MockProvider struct {
	fixturePath string
}

// NewMockProvider creates a MockProvider reading from fixturePath.
func NewMockProvider(fixturePath string) *MockProvider {
	return &MockProvider{fixturePath: fixturePath}
}

type mockFixtureItem struct {
	Match struct {
		ID                  string       `json:"id"`
		Sport               models.Sport `json:"sport"`
		League              string       `json:"league"`
		IsFriendly          bool         `json:"is_friendly"`
		HomeTeam            string       `json:"home_team"`
		AwayTeam            string       `json:"away_team"`
		KickoffHoursFromNow int          `json:"kickoff_hours_from_now"`
	} `json:"match"`
	Markets []models.MarketOdds `json:"markets"`
}

func (m *MockProvider) FetchUpcoming(_ context.Context, sport models.Sport, windowHours int) ([]models.MatchWithOdds, error) {
	raw, err := os.ReadFile(m.fixturePath)
	if err != nil {
		return nil, fmt.Errorf("read mock slate %s: %w", m.fixturePath, err)
	}
	var items []mockFixtureItem
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, fmt.Errorf("parse mock slate: %w", err)
	}

	now := time.Now().UTC()
	var out []models.MatchWithOdds
	for _, it := range items {
		if sport != "" && it.Match.Sport != sport {
			continue
		}
		if windowHours > 0 && it.Match.KickoffHoursFromNow > windowHours {
			continue
		}
		out = append(out, models.MatchWithOdds{
			Match: models.Match{
				ID:          it.Match.ID,
				Sport:       it.Match.Sport,
				League:      it.Match.League,
				IsFriendly:  it.Match.IsFriendly,
				HomeTeam:    it.Match.HomeTeam,
				AwayTeam:    it.Match.AwayTeam,
				KickoffTime: now.Add(time.Duration(it.Match.KickoffHoursFromNow) * time.Hour),
			},
			Markets: it.Markets,
		})
	}
	return out, nil
}
