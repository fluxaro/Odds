package odds

import (
	"bet-scanner/internal/models"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestSportyBetFootballFetcher(t *testing.T) {
	nowMs := time.Now().Add(3 * time.Hour).UnixMilli()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"data": {
				"tournaments": [{
					"name": "Premier League",
					"events": [{
						"eventId": "sr:match:123",
						"homeTeamName": "Arsenal",
						"awayTeamName": "Chelsea",
						"estimateStartTime": ` + itoa64(nowMs) + `,
						"markets": [
							{"id": "18", "desc": "Over/Under", "specifier": "total=2.5", "outcomes": [{"desc": "Over 2.5", "odds": "1.85"}]},
							{"id": "29", "desc": "GG/NG", "specifier": "", "outcomes": [{"desc": "Yes", "odds": "1.72"}]}
						]
					}]
				}]
			}
		}`))
	}))
	defer srv.Close()

	client := NewPoliteClient(5*time.Second, 0, 1)
	f := NewSportyBetFootballFetcher(srv.URL, client)
	matches, err := f.FetchUpcoming(context.Background(), models.SportFootball, 12)
	if err != nil {
		t.Fatalf("FetchUpcoming failed: %v", err)
	}
	if len(matches) != 1 {
		t.Fatalf("expected 1 match, got %d", len(matches))
	}
	if len(matches[0].Markets) != 2 {
		t.Fatalf("expected 2 normalized markets, got %d", len(matches[0].Markets))
	}
	if matches[0].Markets[0].Code != models.MarketFTOver25 {
		t.Fatalf("expected FT_OVER_2_5, got %s", matches[0].Markets[0].Code)
	}
}

func TestSportyBetBasketballFetcherSeparatesOT(t *testing.T) {
	nowMs := time.Now().Add(4 * time.Hour).UnixMilli()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"data": {
				"tournaments": [{
					"name": "NBA",
					"events": [{
						"eventId": "sr:match:456",
						"homeTeamName": "Milwaukee Bucks",
						"awayTeamName": "Miami Heat",
						"estimateStartTime": ` + itoa64(nowMs) + `,
						"markets": [
							{"desc": "1X2 (Excl. OT)", "specifier": "", "outcomes": [{"desc": "Home", "odds": "1.65"}]},
							{"desc": "Winner (Incl. OT)", "specifier": "", "outcomes": [{"desc": "Home", "odds": "1.56"}]},
							{"desc": "Handicap (Incl. OT)", "specifier": "hcp=-4.5", "outcomes": [{"desc": "Home -4.5", "odds": "1.86"}]},
							{"desc": "Total (Incl. OT)", "specifier": "total=221.5", "outcomes": [{"desc": "Over 221.5", "odds": "1.85"}]}
						]
					}]
				}]
			}
		}`))
	}))
	defer srv.Close()

	client := NewPoliteClient(5*time.Second, 0, 1)
	f := NewSportyBetBasketballFetcher(srv.URL, client)
	matches, err := f.FetchUpcoming(context.Background(), models.SportBasketball, 12)
	if err != nil {
		t.Fatalf("FetchUpcoming failed: %v", err)
	}
	if len(matches) != 1 {
		t.Fatalf("expected 1 match, got %d", len(matches))
	}
	// 1X2 (Excl. OT) must be excluded, leaving 3 Incl. OT markets
	if len(matches[0].Markets) != 3 {
		t.Fatalf("expected 3 Incl. OT markets, got %d", len(matches[0].Markets))
	}
	for _, mk := range matches[0].Markets {
		if !mk.IncludesOT {
			t.Fatalf("expected IncludesOT=true for %s", mk.Code)
		}
	}
}

func TestSportyBetHandlesBlockGracefully(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	defer srv.Close()

	client := NewPoliteClient(2*time.Second, 0, 0)
	f := NewSportyBetFootballFetcher(srv.URL, client)
	if _, err := f.FetchUpcoming(context.Background(), models.SportFootball, 12); err == nil {
		t.Fatal("expected error on 403 Forbidden")
	}
}

func itoa64(v int64) string {
	if v == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	return string(buf[i:])
}
