package notify

import (
	"bet-scanner/internal/engine"
	"bet-scanner/internal/models"
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestNotifierDeduplicatesAlerts(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	n := &Notifier{
		discordURL: srv.URL,
		client:     srv.Client(),
		sent:       make(map[string]struct{}),
	}

	res := engine.RankedScanResult{
		Picks: []models.Recommendation{
			{
				Match:           models.Match{ID: "m1", Sport: models.SportFootball, HomeTeam: "Arsenal", AwayTeam: "Chelsea"},
				Market:          models.MarketOdds{Code: models.MarketFTOver25, Odd: 1.90},
				FairProbability: 0.65,
				Stake:           25.0,
			},
		},
	}

	if err := n.SendScanAlerts(context.Background(), res); err != nil {
		t.Fatalf("first SendScanAlerts failed: %v", err)
	}
	if err := n.SendScanAlerts(context.Background(), res); err != nil {
		t.Fatalf("second SendScanAlerts failed: %v", err)
	}
	if calls.Load() != 1 {
		t.Fatalf("expected 1 deduplicated webhook call, got %d", calls.Load())
	}
}
