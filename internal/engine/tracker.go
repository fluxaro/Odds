package engine

import (
	"bet-scanner/internal/models"
	"bet-scanner/internal/storage"
	"context"
	"time"
)

// ROISummary holds paper-trading performance metrics.
type ROISummary struct {
	TotalBets   int     `json:"total_bets"`
	SettledBets int     `json:"settled_bets"`
	Wins        int     `json:"wins"`
	Losses      int     `json:"losses"`
	Voids       int     `json:"voids"`
	WinRatePct  float64 `json:"win_rate_pct"`
	TotalStaked float64 `json:"total_staked"`
	NetProfit   float64 `json:"net_profit"`
	ROIPct      float64 `json:"roi_pct"`
}

// Tracker settles picks and computes ROI metrics over stored picks.
type Tracker struct {
	repo *storage.Repository
}

// NewTracker creates a paper-trading & ROI tracker.
func NewTracker(repo *storage.Repository) *Tracker {
	return &Tracker{repo: repo}
}

// SettlePick updates a pick's result (WON, LOST, VOID) in SQLite.
func (t *Tracker) SettlePick(ctx context.Context, pickID int64, result models.PickResult) error {
	return t.repo.UpdatePickResult(ctx, pickID, result)
}

// ComputeROI calculates Win Rate %, Total Staked, Net Profit, and ROI % filtered by sport, market, or date range.
func (t *Tracker) ComputeROI(ctx context.Context, sport models.Sport, market models.MarketCode, from, to time.Time) (ROISummary, error) {
	picks, err := t.repo.QueryPicks(ctx, sport, market, from, to)
	if err != nil {
		return ROISummary{}, err
	}

	var sum ROISummary
	for _, p := range picks {
		if p.Verdict != models.VerdictPlay {
			continue
		}
		sum.TotalBets++
		switch p.Result {
		case models.ResultWon:
			sum.SettledBets++
			sum.Wins++
			sum.TotalStaked += p.Stake
			sum.NetProfit += p.Profit
		case models.ResultLost:
			sum.SettledBets++
			sum.Losses++
			sum.TotalStaked += p.Stake
			sum.NetProfit += p.Profit
		case models.ResultVoid:
			sum.SettledBets++
			sum.Voids++
		}
	}

	decided := sum.Wins + sum.Losses
	if decided > 0 {
		sum.WinRatePct = round2(float64(sum.Wins) / float64(decided) * 100.0)
	}
	sum.TotalStaked = round2(sum.TotalStaked)
	sum.NetProfit = round2(sum.NetProfit)
	if sum.TotalStaked > 0 {
		sum.ROIPct = round2(sum.NetProfit / sum.TotalStaked * 100.0)
	}
	return sum, nil
}
