package engine

import (
	"bet-scanner/internal/models"
	"bet-scanner/internal/rules"
	"bet-scanner/internal/storage"
	"context"
	"testing"
	"time"
)

func TestRankAndSizeAndTracker(t *testing.T) {
	rm := NewRiskManager(rules.RiskConfig{
		Bankroll: 1000, StakingMode: "kelly_fraction", KellyFraction: 0.25,
		MaxStakePct: 3.0, DailyStopLossPct: 8.0, MaxBetsPerDay: 5,
		MinOdds: 1.30, MaxOdds: 3.50, MaxPicks: 2,
	})

	recs := []models.Recommendation{
		{Match: models.Match{ID: "m1", Sport: models.SportFootball, HomeTeam: "A", AwayTeam: "B"}, Market: models.MarketOdds{Code: models.MarketFTOver25, Odd: 1.90}, FairProbability: 0.62, Score: 12, Status: models.VerdictPlay},
		{Match: models.Match{ID: "m2", Sport: models.SportFootball, HomeTeam: "C", AwayTeam: "D"}, Market: models.MarketOdds{Code: models.MarketFTGG, Odd: 1.80}, FairProbability: 0.60, Score: 10, Status: models.VerdictPlay},
		{Match: models.Match{ID: "m3", Sport: models.SportFootball, HomeTeam: "E", AwayTeam: "F"}, Market: models.MarketOdds{Code: models.MarketFTDC, Odd: 1.50}, FairProbability: 0.70, Score: 8, Status: models.VerdictPlay},
	}

	ranked := RankAndSize(recs, rm, 2, 0, 0)
	if len(ranked.Picks) != 2 {
		t.Fatalf("expected 2 ranked picks (limit=2), got %d", len(ranked.Picks))
	}
	if ranked.ParlayWarning == "" {
		t.Fatal("expected parlay warning when >1 pick selected")
	}

	db, err := storage.OpenSQLite(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	repo := storage.NewRepository(db)
	ctx := context.Background()
	runID, _ := repo.RecordScanRun(ctx, models.SportFootball, 2)
	id1, _ := repo.LogPick(ctx, runID, ranked.Picks[0])
	id2, _ := repo.LogPick(ctx, runID, ranked.Picks[1])

	tracker := NewTracker(repo)
	_ = tracker.SettlePick(ctx, id1, models.ResultWon)
	_ = tracker.SettlePick(ctx, id2, models.ResultLost)

	roi, err := tracker.ComputeROI(ctx, models.SportFootball, "", time.Time{}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if roi.TotalBets != 2 || roi.Wins != 1 || roi.Losses != 1 || roi.WinRatePct != 50.0 {
		t.Fatalf("unexpected ROI summary: %+v", roi)
	}
}
