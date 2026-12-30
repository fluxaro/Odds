package engine

import (
	"bet-scanner/internal/models"
	"bet-scanner/internal/rules"
	"testing"
	"time"
)

func TestEvaluateMatchRulesAndGuards(t *testing.T) {
	now := time.Now().UTC()
	rs := rules.RuleSet{
		Risk: rules.RiskConfig{
			Bankroll: 1000, StakingMode: "kelly_fraction", KellyFraction: 0.25,
			MaxStakePct: 3.0, DailyStopLossPct: 8.0, MaxBetsPerDay: 5,
			MinOdds: 1.30, MaxOdds: 3.50, MaxPicks: 5,
		},
		Guards: rules.GuardsConfig{
			MinRecentGames: 5, MaxDataAgeHours: 2.0, SkipFriendlies: true, KeyPlayerOutPenalty: 0.10,
		},
		FootballRules: []rules.FootballRule{
			{Name: "Over 2.5", Market: models.MarketFTOver25, MinOdd: 1.65, MinCombinedScoring: 2.8, MinOver25Rate: 0.60},
		},
		BasketballRules: []rules.BasketballRule{
			{Name: "Home Spread", Market: models.MarketBBSpreadOT, MinOdd: 1.75, MinPPGDiff: 4.0},
		},
	}

	fbMatch := models.MatchWithOdds{
		Match:   models.Match{ID: "fb1", Sport: models.SportFootball, HomeTeam: "Arsenal", AwayTeam: "Chelsea", KickoffTime: now.Add(3 * time.Hour)},
		Markets: []models.MarketOdds{{Code: models.MarketFTOver25, Odd: 1.88, Line: 2.5}},
	}
	fbHome := models.TeamStats{TeamName: "Arsenal", MatchesPlayed: 10, ScoringAvg: 2.2, HomeScoringAvg: 2.4, Over25Rate: 0.70, UpdatedAt: now}
	fbAway := models.TeamStats{TeamName: "Chelsea", MatchesPlayed: 10, ScoringAvg: 1.8, AwayScoringAvg: 1.7, Over25Rate: 0.75, UpdatedAt: now}

	recs := EvaluateMatch(rs, fbMatch, fbHome, fbAway, now)
	if len(recs) != 1 || recs[0].Status != models.VerdictPlay {
		t.Fatalf("expected football PLAY, got %+v", recs)
	}

	// Friendly guard -> SKIP
	fbMatch.Match.IsFriendly = true
	recsFriendly := EvaluateMatch(rs, fbMatch, fbHome, fbAway, now)
	if recsFriendly[0].Status != models.VerdictSkip {
		t.Fatalf("expected friendly match to be SKIP, got %s", recsFriendly[0].Status)
	}

	// Stale data guard -> WATCH
	fbMatch.Match.IsFriendly = false
	fbHome.UpdatedAt = now.Add(-4 * time.Hour)
	recsStale := EvaluateMatch(rs, fbMatch, fbHome, fbAway, now)
	if recsStale[0].Status != models.VerdictWatch {
		t.Fatalf("expected stale data to be WATCH, got %s", recsStale[0].Status)
	}
}
