package telegram

import (
	"bet-scanner/internal/config"
	"bet-scanner/internal/engine"
	"bet-scanner/internal/models"
	"bet-scanner/internal/odds"
	"bet-scanner/internal/rules"
	"bet-scanner/internal/stats"
	"bet-scanner/internal/storage"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// ScanFunc runs a scan for the given sport and returns ranked picks + pick IDs.
type ScanFunc func(ctx context.Context, sport models.Sport) (engine.RankedScanResult, []int64, error)

// SyncFunc triggers a manual league/team stats sync and returns the number of teams updated.
type SyncFunc func(ctx context.Context) (int, error)

// Bot implements a long-polling Telegram bot for bet-scanner.
type Bot struct {
	token         string
	allowedChatID int64
	apiBase       string
	client        *http.Client
	cfg           config.Config
	rs            rules.RuleSet
	repo          *storage.Repository
	tracker       *engine.Tracker
	resolver      *stats.TeamResolver
	fbProv        stats.StatsProvider
	bbProv        stats.StatsProvider
	scanFn        ScanFunc
	syncFn        SyncFunc
	source        string
	slatePath     string
	windowHours   int
}

// Config configures the Telegram bot.
type BotConfig struct {
	Token         string
	AllowedChatID int64
	APIBase       string // Optional override for testing (defaults to https://api.telegram.org)
	Cfg           config.Config
	Rules         rules.RuleSet
	Repo          *storage.Repository
	Resolver      *stats.TeamResolver
	FBProv        stats.StatsProvider
	BBProv        stats.StatsProvider
	ScanFn        ScanFunc
	SyncFn        SyncFunc
	Source        string
	SlatePath     string
	WindowHours   int
}

// NewBot creates a configured Telegram bot.
func NewBot(bc BotConfig) *Bot {
	apiBase := strings.TrimRight(bc.APIBase, "/")
	if apiBase == "" {
		apiBase = "https://api.telegram.org"
	}
	return &Bot{
		token:         bc.Token,
		allowedChatID: bc.AllowedChatID,
		apiBase:       apiBase,
		client:        &http.Client{Timeout: 35 * time.Second},
		cfg:           bc.Cfg,
		rs:            bc.Rules,
		repo:          bc.Repo,
		tracker:       engine.NewTracker(bc.Repo),
		resolver:      bc.Resolver,
		fbProv:        bc.FBProv,
		bbProv:        bc.BBProv,
		scanFn:        bc.ScanFn,
		syncFn:        bc.SyncFn,
		source:        bc.Source,
		slatePath:     bc.SlatePath,
		windowHours:   bc.WindowHours,
	}
}

type update struct {
	UpdateID int64 `json:"update_id"`
	Message  *struct {
		Chat struct {
			ID int64 `json:"id"`
		} `json:"chat"`
		Text string `json:"text"`
	} `json:"message"`
}

// Run starts the long-polling loop until ctx is cancelled.
func (b *Bot) Run(ctx context.Context) error {
	if b.token == "" {
		return fmt.Errorf("TELEGRAM_BOT_TOKEN is required for -bot mode")
	}
	log.Printf("Telegram bot polling started (allowed chat ID: %d, 0=any)", b.allowedChatID)

	var offset int64
	for {
		if ctx.Err() != nil {
			return nil
		}
		updates, err := b.getUpdates(ctx, offset)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			log.Printf("telegram getUpdates error: %v", err)
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(3 * time.Second):
			}
			continue
		}

		for _, u := range updates {
			if u.UpdateID >= offset {
				offset = u.UpdateID + 1
			}
			if u.Message == nil || strings.TrimSpace(u.Message.Text) == "" {
				continue
			}
			chatID := u.Message.Chat.ID
			if b.allowedChatID != 0 && chatID != b.allowedChatID {
				continue
			}
			reply := b.HandleCommand(ctx, u.Message.Text)
			if err := b.SendMessage(ctx, chatID, reply); err != nil {
				log.Printf("telegram sendMessage error: %v", err)
			}
		}
	}
}

// HandleCommand processes a single Telegram text command and returns the reply text.
func (b *Bot) HandleCommand(ctx context.Context, text string) string {
	fields := strings.Fields(strings.TrimSpace(text))
	if len(fields) == 0 {
		return helpText()
	}
	cmd := strings.ToLower(fields[0])
	// Strip @botname suffix if sent in a group
	if idx := strings.IndexByte(cmd, '@'); idx > 0 {
		cmd = cmd[:idx]
	}

	switch cmd {
	case "/start", "/help":
		return helpText()
	case "/scan":
		var sport models.Sport
		if len(fields) > 1 {
			s := models.Sport(strings.ToLower(fields[1]))
			if !models.IsValidSport(s) {
				return "Invalid sport. Use: /scan [football|basketball]"
			}
			sport = s
		}
		return b.handleScan(ctx, sport)
	case "/check":
		return b.handleCheck(ctx, strings.TrimSpace(strings.TrimPrefix(text, fields[0])))
	case "/roi":
		var sport models.Sport
		if len(fields) > 1 {
			s := models.Sport(strings.ToLower(fields[1]))
			if models.IsValidSport(s) {
				sport = s
			}
		}
		return b.handleROI(ctx, sport)
	case "/settle":
		return b.handleSettle(ctx, fields[1:])
	case "/sync":
		if b.syncFn == nil {
			return "Team sync is not configured."
		}
		n, err := b.syncFn(ctx)
		if err != nil {
			return fmt.Sprintf("Team sync failed: %v", err)
		}
		return fmt.Sprintf("Team & standings sync completed: %d teams updated in SQLite.", n)
	case "/status":
		return b.handleStatus(ctx)
	default:
		return "Unknown command. Send /help to see available commands."
	}
}

func (b *Bot) handleScan(ctx context.Context, sport models.Sport) string {
	if b.scanFn == nil {
		return "Scan function not configured."
	}
	res, ids, err := b.scanFn(ctx, sport)
	if err != nil {
		return fmt.Sprintf("Scan error: %v", err)
	}
	if len(res.Picks) == 0 {
		return fmt.Sprintf("No qualifying PLAY picks found in the next %dh.", b.windowHours)
	}
	var out strings.Builder
	out.WriteString(fmt.Sprintf("SportyBet Scan (next %dh) — %d Picks:\n\n", b.windowHours, len(res.Picks)))
	for i, p := range res.Picks {
		var id int64
		if i < len(ids) {
			id = ids[i]
		}
		out.WriteString(fmt.Sprintf("%d. (#%d) [%s] %s vs %s\n   Market: %s @ %.2f | Fair: %.1f%% | Stake: $%.2f\n",
			i+1, id, p.Match.Sport, p.Match.HomeTeam, p.Match.AwayTeam, p.Market.Code, p.Market.Odd, p.FairProbability*100, p.Stake))
	}
	if res.ParlayWarning != "" {
		out.WriteString("\n" + res.ParlayWarning)
	}
	return out.String()
}

func (b *Bot) handleCheck(ctx context.Context, arg string) string {
	arg = strings.TrimSpace(arg)
	if arg == "" {
		return "Usage: /check Arsenal vs Chelsea\nor: /check basketball Bucks vs Heat"
	}

	sport := models.SportFootball
	lower := strings.ToLower(arg)
	if strings.HasPrefix(lower, "basketball ") {
		sport = models.SportBasketball
		arg = strings.TrimSpace(arg[len("basketball "):])
	} else if strings.HasPrefix(lower, "football ") {
		arg = strings.TrimSpace(arg[len("football "):])
	}

	parts := strings.Split(arg, " vs ")
	if len(parts) != 2 {
		parts = strings.Split(arg, " VS ")
	}
	if len(parts) != 2 {
		return "Please format as: /check HomeTeam vs AwayTeam"
	}
	homeName := strings.TrimSpace(parts[0])
	awayName := strings.TrimSpace(parts[1])

	prov := b.fbProv
	if sport == models.SportBasketball {
		prov = b.bbProv
	}
	kickoff := time.Now().UTC().Add(3 * time.Hour)
	home, err := prov.FetchTeamStats(ctx, sport, homeName, kickoff)
	if err != nil {
		return fmt.Sprintf("Failed to fetch %s stats: %v", homeName, err)
	}
	away, err := prov.FetchTeamStats(ctx, sport, awayName, kickoff)
	if err != nil {
		return fmt.Sprintf("Failed to fetch %s stats: %v", awayName, err)
	}

	// Build baseline markets to evaluate against rules
	sampleMarkets := []models.MarketOdds{
		{Code: models.MarketFTOver25, Odd: 1.85, Line: 2.5},
		{Code: models.MarketFTGG, Odd: 1.75},
		{Code: models.MarketFTDNB, Odd: 1.65},
		{Code: models.MarketFTDC, Odd: 1.42},
	}
	if sport == models.SportBasketball {
		sampleMarkets = []models.MarketOdds{
			{Code: models.MarketBBTotalOT, Odd: 1.85, Line: 220.5, IncludesOT: true},
			{Code: models.MarketBBSpreadOT, Odd: 1.85, Line: -3.5, IncludesOT: true},
		}
	}

	m := models.MatchWithOdds{
		Match: models.Match{
			ID:          "manual-check",
			Sport:       sport,
			HomeTeam:    home.TeamName,
			AwayTeam:    away.TeamName,
			KickoffTime: kickoff,
		},
		Markets: sampleMarkets,
	}
	recs := engine.EvaluateMatch(b.rs, m, home, away, time.Now().UTC())

	var out strings.Builder
	out.WriteString(fmt.Sprintf("%s vs %s (%s)\n", home.TeamName, away.TeamName, sport))
	out.WriteString(fmt.Sprintf("Home: Form %s | Avg %.2f/%.2f | Out: %d\n", home.RecentForm, home.ScoringAvg, home.ConcedingAvg, home.KeyPlayersOutCount()))
	out.WriteString(fmt.Sprintf("Away: Form %s | Avg %.2f/%.2f | Out: %d\n\n", away.RecentForm, away.ScoringAvg, away.ConcedingAvg, away.KeyPlayersOutCount()))
	for _, r := range recs {
		out.WriteString(fmt.Sprintf("- %s: %s (Fair %.1f%%)\n", r.Market.Code, r.Status, r.FairProbability*100))
		if len(r.Reasons) > 0 {
			out.WriteString("  " + r.Reasons[len(r.Reasons)-1] + "\n")
		}
	}
	return out.String()
}

func (b *Bot) handleROI(ctx context.Context, sport models.Sport) string {
	sum, err := b.tracker.ComputeROI(ctx, sport, "", time.Time{}, time.Time{})
	if err != nil {
		return fmt.Sprintf("ROI error: %v", err)
	}
	var out strings.Builder
	out.WriteString(fmt.Sprintf("ROI Summary:\nBets: %d (Settled %d | W:%d L:%d V:%d)\nWin Rate: %.1f%%\nStaked: $%.2f | Net Profit: $%.2f\nROI: %.2f%%\n",
		sum.TotalBets, sum.SettledBets, sum.Wins, sum.Losses, sum.Voids, sum.WinRatePct, sum.TotalStaked, sum.NetProfit, sum.ROIPct))

	picks, err := b.repo.QueryPicks(ctx, sport, "", time.Time{}, time.Time{})
	if err == nil && len(picks) > 0 {
		out.WriteString("\nRecent Picks:\n")
		limit := min(5, len(picks))
		for i := 0; i < limit; i++ {
			p := picks[i]
			out.WriteString(fmt.Sprintf("#%d %s | %s @ %.2f | %s ($%.2f)\n", p.ID, p.MatchLabel, p.Market, p.Odd, p.Result, p.Profit))
		}
	}
	return out.String()
}

func (b *Bot) handleSettle(ctx context.Context, args []string) string {
	var idStr, resStr string
	switch {
	case len(args) == 1 && strings.Contains(args[0], "="):
		idStr, resStr, _ = strings.Cut(args[0], "=")
	case len(args) >= 2:
		idStr, resStr = args[0], args[1]
	default:
		return "Usage: /settle <id> <WON|LOST|VOID>"
	}

	id, err := strconv.ParseInt(strings.TrimSpace(idStr), 10, 64)
	if err != nil {
		return fmt.Sprintf("Invalid pick ID %q", idStr)
	}
	res := models.PickResult(strings.ToUpper(strings.TrimSpace(resStr)))
	if err := b.tracker.SettlePick(ctx, id, res); err != nil {
		return fmt.Sprintf("Settle failed: %v", err)
	}
	return fmt.Sprintf("Pick #%d settled as %s.", id, res)
}

func (b *Bot) handleStatus(ctx context.Context) string {
	bets, pnl, _ := b.repo.GetTodayStats(ctx, time.Now().UTC())
	liveStats := "Demo profiles (set API_SPORTS_KEY for live stats)"
	if b.cfg.APIs.FootballAPIKey != "" || b.cfg.APIs.BasketballAPIKey != "" {
		liveStats = "Live API-Sports enabled"
	}
	return fmt.Sprintf(
		"bet-scanner Status:\nSource: %s (region: %s, window: %dh)\nStats: %s\nBankroll: $%.2f | Max Picks: %d | Staking: %s\nToday: %d/%d bets | PnL: $%.2f",
		b.source, b.cfg.SportyBet.Region, b.windowHours, liveStats,
		b.rs.Risk.Bankroll, b.rs.Risk.MaxPicks, b.rs.Risk.StakingMode,
		bets, b.rs.Risk.MaxBetsPerDay, pnl,
	)
}

func (b *Bot) getUpdates(ctx context.Context, offset int64) ([]update, error) {
	url := fmt.Sprintf("%s/bot%s/getUpdates?timeout=25&offset=%d", b.apiBase, b.token, offset)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := b.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var payload struct {
		OK     bool     `json:"ok"`
		Result []update `json:"result"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil, err
	}
	if !payload.OK {
		return nil, fmt.Errorf("telegram getUpdates returned ok=false")
	}
	return payload.Result, nil
}

// SendMessage sends a plain text message to chatID.
func (b *Bot) SendMessage(ctx context.Context, chatID int64, text string) error {
	url := fmt.Sprintf("%s/bot%s/sendMessage", b.apiBase, b.token)
	raw, err := json.Marshal(map[string]any{
		"chat_id": chatID,
		"text":    text,
	})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := b.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("telegram sendMessage status %d", resp.StatusCode)
	}
	return nil
}

func helpText() string {
	return `bet-scanner Telegram Bot Commands:
/scan [football|basketball] - Scan next 12h SportyBet slate
/check <Home> vs <Away> - Check a specific match (prefix with "basketball" for NBA)
/roi [football|basketball] - View paper-trading ROI & recent picks
/settle <id> <WON|LOST|VOID> - Settle a logged pick
/sync - Manually sync all configured league teams & standings
/status - View scanner config, bankroll & today's PnL`
}

// Ensure odds import is referenced if needed for future slate lookup in /check.
var _ = odds.PreFilter
