package notify

import (
	"bet-scanner/internal/engine"
	"bet-scanner/internal/models"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

// Notifier sends qualifying PLAY picks to Telegram and/or Discord with deduplication.
type Notifier struct {
	telegramToken  string
	telegramChatID string
	discordURL     string
	client         *http.Client
	mu             sync.Mutex
	sent           map[string]struct{}
}

// NewFromEnv creates a Notifier from TELEGRAM_BOT_TOKEN, TELEGRAM_CHAT_ID, and DISCORD_WEBHOOK_URL.
func NewFromEnv() *Notifier {
	return &Notifier{
		telegramToken:  strings.TrimSpace(os.Getenv("TELEGRAM_BOT_TOKEN")),
		telegramChatID: strings.TrimSpace(os.Getenv("TELEGRAM_CHAT_ID")),
		discordURL:     strings.TrimSpace(os.Getenv("DISCORD_WEBHOOK_URL")),
		client:         &http.Client{Timeout: 8 * time.Second},
		sent:           make(map[string]struct{}),
	}
}

// Enabled reports whether at least one alert channel is configured.
func (n *Notifier) Enabled() bool {
	return (n.telegramToken != "" && n.telegramChatID != "") || n.discordURL != ""
}

// SendScanAlerts sends newly discovered PLAY picks to configured channels.
func (n *Notifier) SendScanAlerts(ctx context.Context, res engine.RankedScanResult) error {
	if !n.Enabled() || len(res.Picks) == 0 {
		return nil
	}

	var fresh []models.Recommendation
	n.mu.Lock()
	for _, p := range res.Picks {
		key := fmt.Sprintf("%s:%s", p.Match.ID, p.Market.Code)
		if _, exists := n.sent[key]; !exists {
			n.sent[key] = struct{}{}
			fresh = append(fresh, p)
		}
	}
	n.mu.Unlock()

	if len(fresh) == 0 {
		return nil
	}

	msg := formatAlertMessage(fresh, res.ParlayWarning)
	if n.telegramToken != "" && n.telegramChatID != "" {
		if err := n.postJSON(ctx, fmt.Sprintf("https://api.telegram.org/bot%s/sendMessage", n.telegramToken), map[string]any{
			"chat_id": n.telegramChatID,
			"text":    msg,
		}); err != nil {
			return fmt.Errorf("telegram alert: %w", err)
		}
	}
	if n.discordURL != "" {
		if err := n.postJSON(ctx, n.discordURL, map[string]any{
			"content": msg,
		}); err != nil {
			return fmt.Errorf("discord alert: %w", err)
		}
	}
	return nil
}

func (n *Notifier) postJSON(ctx context.Context, url string, payload any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := n.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("webhook returned status %d", resp.StatusCode)
	}
	return nil
}

func formatAlertMessage(picks []models.Recommendation, warning string) string {
	var b strings.Builder
	b.WriteString("SportyBet Scanner — New Qualifying Picks:\n")
	for i, p := range picks {
		b.WriteString(fmt.Sprintf("%d. [%s] %s vs %s | %s @ %.2f | Fair: %.1f%% | Stake: $%.2f\n",
			i+1, p.Match.Sport, p.Match.HomeTeam, p.Match.AwayTeam, p.Market.Code, p.Market.Odd, p.FairProbability*100, p.Stake))
	}
	if warning != "" {
		b.WriteString("Note: " + warning)
	}
	return b.String()
}
