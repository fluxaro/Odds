package odds

import (
	"bet-scanner/internal/models"
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestMockProviderAndPreFilter(t *testing.T) {
	mp := NewMockProvider(filepath.Join("..", "..", "configs", "mock_slate.json"))
	matches, err := mp.FetchUpcoming(context.Background(), models.SportFootball, 12)
	if err != nil {
		t.Fatalf("FetchUpcoming failed: %v", err)
	}
	if len(matches) != 2 {
		t.Fatalf("expected 2 football matches, got %d", len(matches))
	}

	filtered := PreFilter(matches, FilterConfig{
		Now:             time.Now().UTC(),
		MinHours:        1,
		MaxHours:        4,
		LeagueWhitelist: []string{"Premier League"},
		MinOdds:         1.40,
		MaxOdds:         2.50,
		SkipFriendlies:  true,
	})
	if len(filtered) != 1 || filtered[0].Match.ID != "sb-fb-101" {
		t.Fatalf("unexpected pre-filter result: %+v", filtered)
	}
	// 1.38 FT_DC should have been stripped by MinOdds=1.40
	for _, mk := range filtered[0].Markets {
		if mk.Odd < 1.40 {
			t.Fatalf("expected market odd >= 1.40, got %v", mk.Odd)
		}
	}
}
