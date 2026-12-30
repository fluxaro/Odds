package telegram

import (
	"bet-scanner/internal/config"
	"bet-scanner/internal/engine"
	"bet-scanner/internal/models"
	"bet-scanner/internal/rules"
	"bet-scanner/internal/stats"
	"bet-scanner/internal/storage"
	"context"
	"path/filepath"
	"strings"
	"testing"
)

func TestBotCommands(t *testing.T) {
	db, err := storage.OpenSQLite(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	repo := storage.NewRepository(db)

	rs, err := rules.Load(filepath.Join("..", "..", "configs", "rules.example.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	res, err := stats.NewTeamResolver(filepath.Join("..", "..", "configs", "team_aliases.yaml"))
	if err != nil {
		t.Fatal(err)
	}

	fbProv := stats.NewCachedProvider(stats.NewFootballAPIClient("", "", 0), repo, res, 0)
	bbProv := stats.NewCachedProvider(stats.NewBasketballAPIClient("", "", 0), repo, res, 0)

	bot := NewBot(BotConfig{
		Token:       "test-token",
		Cfg:         config.Config{SportyBet: config.SportyBetConfig{Region: "ng"}},
		Rules:       rs,
		Repo:        repo,
		Resolver:    res,
		FBProv:      fbProv,
		BBProv:      bbProv,
		Source:      "sportybet",
		WindowHours: 12,
		ScanFn: func(ctx context.Context, sport models.Sport) (engine.RankedScanResult, []int64, error) {
			runID, _ := repo.RecordScanRun(ctx, sport, 5)
			rec := models.Recommendation{
				Match:           models.Match{ID: "m1", Sport: models.SportFootball, HomeTeam: "Arsenal", AwayTeam: "Chelsea"},
				Market:          models.MarketOdds{Code: models.MarketFTOver25, Odd: 1.95},
				FairProbability: 0.65,
				Stake:           30.0,
				Status:          models.VerdictPlay,
			}
			id, _ := repo.LogPick(ctx, runID, rec)
			return engine.RankedScanResult{Picks: []models.Recommendation{rec}}, []int64{id}, nil
		},
	})

	ctx := context.Background()
	if help := bot.HandleCommand(ctx, "/help"); !strings.Contains(help, "/scan") {
		t.Fatalf("unexpected /help output: %s", help)
	}
	if scan := bot.HandleCommand(ctx, "/scan"); !strings.Contains(scan, "Arsenal vs Chelsea") {
		t.Fatalf("unexpected /scan output: %s", scan)
	}
	if chk := bot.HandleCommand(ctx, "/check Arsenal vs Chelsea"); !strings.Contains(chk, "FT_OVER_2_5") {
		t.Fatalf("unexpected /check output: %s", chk)
	}
	if stl := bot.HandleCommand(ctx, "/settle 1 WON"); !strings.Contains(stl, "settled as WON") {
		t.Fatalf("unexpected /settle output: %s", stl)
	}
	if roi := bot.HandleCommand(ctx, "/roi"); !strings.Contains(roi, "Win Rate: 100.0%") {
		t.Fatalf("unexpected /roi output: %s", roi)
	}
	if st := bot.HandleCommand(ctx, "/status"); !strings.Contains(st, "window: 12h") {
		t.Fatalf("unexpected /status output: %s", st)
	}
}
