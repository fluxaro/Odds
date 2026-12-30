package storage

import (
	"bet-scanner/internal/models"
	"context"
	"testing"
	"time"
)

func TestRepositoryIntegration(t *testing.T) {
	db, err := OpenSQLite(":memory:")
	if err != nil {
		t.Fatalf("OpenSQLite failed: %v", err)
	}
	defer db.Close()

	repo := NewRepository(db)
	ctx := context.Background()

	// Cache set & hit
	now := time.Now().UTC()
	ts := models.TeamStats{
		TeamName:   "Arsenal",
		Sport:      models.SportFootball,
		ScoringAvg: 2.2,
		UpdatedAt:  now,
	}
	if err := repo.SetTeamStats(ctx, ts); err != nil {
		t.Fatalf("SetTeamStats: %v", err)
	}
	got, hit, err := repo.GetTeamStats(ctx, "arsenal", models.SportFootball, 15*time.Minute)
	if err != nil || !hit {
		t.Fatalf("expected cache hit, got hit=%v err=%v", hit, err)
	}
	if got.ScoringAvg != 2.2 {
		t.Fatalf("ScoringAvg = %v, want 2.2", got.ScoringAvg)
	}

	// Scan run + pick logging + settlement + today stats
	runID, err := repo.RecordScanRun(ctx, models.SportFootball, 5)
	if err != nil {
		t.Fatalf("RecordScanRun: %v", err)
	}

	pickID, err := repo.LogPick(ctx, runID, models.Recommendation{
		Match: models.Match{
			ID:       "m1",
			Sport:    models.SportFootball,
			HomeTeam: "Arsenal",
			AwayTeam: "Chelsea",
		},
		Market: models.MarketOdds{
			Code: models.MarketFTOver25,
			Odd:  1.90,
		},
		Stake:   20.0,
		Status:  models.VerdictPlay,
		Reasons: []string{"High scoring"},
	})
	if err != nil {
		t.Fatalf("LogPick: %v", err)
	}

	if err := repo.UpdatePickResult(ctx, pickID, models.ResultWon); err != nil {
		t.Fatalf("UpdatePickResult: %v", err)
	}

	bets, pnl, err := repo.GetTodayStats(ctx, now)
	if err != nil {
		t.Fatalf("GetTodayStats: %v", err)
	}
	if bets != 1 || pnl != 18.0 {
		t.Fatalf("got bets=%d pnl=%v, want bets=1 pnl=18.0", bets, pnl)
	}

	picks, err := repo.QueryPicks(ctx, models.SportFootball, models.MarketFTOver25, time.Time{}, time.Time{})
	if err != nil || len(picks) != 1 {
		t.Fatalf("QueryPicks = %d, err=%v", len(picks), err)
	}
}
