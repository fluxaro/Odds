package engine

import (
	"bet-scanner/internal/rules"
	"testing"
)

func TestRiskManager(t *testing.T) {
	cfg := rules.RiskConfig{
		Bankroll:         1000,
		StakingMode:      "kelly_fraction",
		KellyFraction:    0.25,
		FlatPct:          2.0,
		MaxStakePct:      3.0,
		DailyStopLossPct: 8.0, // -$80
		MaxBetsPerDay:    5,
		MinOdds:          1.35,
		MaxOdds:          3.50,
	}
	rm := NewRiskManager(cfg)

	// Stop-loss triggered
	if ok, _ := rm.CanPlaceBet(1, -80.0, 1.80); ok {
		t.Fatal("expected stop-loss to block bet at -80 PnL")
	}
	// Daily bet limit reached
	if ok, _ := rm.CanPlaceBet(5, 10.0, 1.80); ok {
		t.Fatal("expected max_bets_per_day to block bet")
	}
	// Odds out of range
	if ok, _ := rm.CanPlaceBet(0, 0, 1.20); ok {
		t.Fatal("expected odd below min_odds to be blocked")
	}
	if ok, _ := rm.CanPlaceBet(0, 0, 4.00); ok {
		t.Fatal("expected odd above max_odds to be blocked")
	}
	// Valid bet
	if ok, reason := rm.CanPlaceBet(2, -10.0, 2.00); !ok {
		t.Fatalf("expected bet to be allowed, got: %s", reason)
	}

	// Negative edge -> 0 Kelly stake
	if s := rm.CalculateStake(0.40, 2.00); s != 0 {
		t.Fatalf("expected 0 stake for negative EV, got %v", s)
	}
	// Huge edge -> capped at 3% of 1000 = 30
	if s := rm.CalculateStake(0.85, 2.50); s != 30.0 {
		t.Fatalf("expected capped stake 30.0, got %v", s)
	}
	// Moderate edge -> 0.25 * ((0.60*2.0 - 1)/1) * 1000 = 50 -> capped at 30; test smaller edge: 0.54 * 2.0 = 1.08 -> 0.08 * 0.25 * 1000 = 20
	if s := rm.CalculateStake(0.54, 2.00); s != 20.0 {
		t.Fatalf("expected Kelly stake 20.0, got %v", s)
	}

	// Flat pct mode
	cfg.StakingMode = "flat_pct"
	flatRM := NewRiskManager(cfg)
	if s := flatRM.CalculateStake(0.55, 2.00); s != 20.0 {
		t.Fatalf("expected flat stake 20.0, got %v", s)
	}
}
