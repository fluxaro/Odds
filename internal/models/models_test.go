package models

import (
	"testing"
	"time"
)

func TestModelHelpers(t *testing.T) {
	if !IsValidMarketCode(MarketFTOver25) || !IsValidMarketCode(MarketBBTotalOT) {
		t.Fatal("expected valid market codes to return true")
	}
	if IsValidMarketCode("UNKNOWN_CODE") {
		t.Fatal("expected unknown market code to return false")
	}
	if !IsValidSport(SportFootball) || !IsValidSport(SportBasketball) || IsValidSport("tennis") {
		t.Fatal("unexpected IsValidSport behavior")
	}

	mo := MarketOdds{Code: MarketFT1X2, Odd: 2.0}
	if got := mo.ImpliedProbability(); got != 0.5 {
		t.Fatalf("ImpliedProbability = %v, want 0.5", got)
	}
	if got := (MarketOdds{Odd: 0.9}).ImpliedProbability(); got != 0 {
		t.Fatalf("expected 0 implied prob for invalid odd, got %v", got)
	}

	now := time.Now()
	fresh := TeamStats{
		UpdatedAt: now.Add(-1 * time.Hour),
		Players: []PlayerStatus{
			{Name: "A", Status: PlayerOut},
			{Name: "B", Status: PlayerFit},
		},
	}
	if fresh.IsStale(now, 2.0) {
		t.Fatal("expected 1h old stats to be fresh under 2h limit")
	}
	if !fresh.IsStale(now, 0.5) {
		t.Fatal("expected 1h old stats to be stale under 0.5h limit")
	}
	if fresh.KeyPlayersOutCount() != 1 {
		t.Fatalf("KeyPlayersOutCount = %d, want 1", fresh.KeyPlayersOutCount())
	}
}
