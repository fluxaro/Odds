package stats

import (
	"bet-scanner/internal/models"
	"bet-scanner/internal/storage"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestTeamSyncerAndOnDemandAvailability(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/standings":
			_, _ = w.Write([]byte(`{
				"response": [{
					"league": {
						"standings": [[{
							"rank": 1,
							"team": {"id": 42, "name": "Arsenal"},
							"points": 65,
							"goalsDiff": 32,
							"form": "WWWDW",
							"all": {"played": 28, "goals": {"for": 62, "against": 30}},
							"home": {"played": 14, "goals": {"for": 35}},
							"away": {"played": 14, "goals": {"for": 27}}
						}]]
					}
				}]
			}`))
		case "/teams":
			_, _ = w.Write([]byte(`{"response": [{"team": {"id": 42}}]}`))
		case "/injuries":
			_, _ = w.Write([]byte(`{"response": [{"player": {"name": "Star Striker", "type": "Missing Fixture", "reason": "Hamstring"}}]}`))
		default:
			_, _ = w.Write([]byte(`{"response": []}`))
		}
	}))
	defer srv.Close()

	db, err := storage.OpenSQLite(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	repo := storage.NewRepository(db)

	fbClient := NewFootballAPIClient(srv.URL, "test-key", 5*time.Second)
	syncer := NewTeamSyncer(repo, fbClient, []int{39}, 2025, 72*time.Hour)

	ctx := context.Background()
	count, err := syncer.SyncNow(ctx)
	if err != nil {
		t.Fatalf("SyncNow failed: %v", err)
	}
	if count != 1 {
		t.Fatalf("expected 1 synced team, got %d", count)
	}

	standing, ok, err := repo.GetStanding(ctx, "Arsenal", models.SportFootball)
	if err != nil || !ok || standing.Rank != 1 {
		t.Fatalf("expected rank 1 standing in SQLite, got %+v ok=%v err=%v", standing, ok, err)
	}

	// Now verify CachedProvider uses 72h cached baseline BUT fetches injuries on-demand!
	cp := NewCachedProvider(fbClient, repo, nil, 72*time.Hour)
	ts, err := cp.FetchTeamStats(ctx, models.SportFootball, "Arsenal", time.Now().Add(3*time.Hour))
	if err != nil {
		t.Fatalf("FetchTeamStats failed: %v", err)
	}
	if len(ts.Players) != 1 || ts.Players[0].Name != "Star Striker" {
		t.Fatalf("expected on-demand injury to be attached, got %+v", ts.Players)
	}
}
