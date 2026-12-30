package engine

import (
	"bet-scanner/internal/rules"
	"fmt"
	"math"
)

// RiskManager enforces daily stop-loss, bet count limits, odds bounds, and stake sizing.
type RiskManager struct {
	cfg rules.RiskConfig
}

// NewRiskManager constructs a RiskManager from validated RiskConfig.
func NewRiskManager(cfg rules.RiskConfig) *RiskManager {
	return &RiskManager{cfg: cfg}
}

// CanPlaceBet checks daily stop-loss, daily bet limit, and allowed odds range.
func (rm *RiskManager) CanPlaceBet(todayBets int, todayPnL, odd float64) (bool, string) {
	if todayBets >= rm.cfg.MaxBetsPerDay {
		return false, fmt.Sprintf("daily bet limit reached (%d/%d)", todayBets, rm.cfg.MaxBetsPerDay)
	}
	stopLossLimit := -(rm.cfg.Bankroll * (rm.cfg.DailyStopLossPct / 100.0))
	if todayPnL <= stopLossLimit {
		return false, fmt.Sprintf("daily stop-loss triggered (PnL %.2f <= %.2f)", todayPnL, stopLossLimit)
	}
	if odd < rm.cfg.MinOdds || odd > rm.cfg.MaxOdds {
		return false, fmt.Sprintf("odd %.2f outside allowed range [%.2f, %.2f]", odd, rm.cfg.MinOdds, rm.cfg.MaxOdds)
	}
	return true, ""
}

// CalculateStake returns the recommended stake in currency units, capped at MaxStakePct.
func (rm *RiskManager) CalculateStake(fairProb, odd float64) float64 {
	if odd <= 1.0 || fairProb <= 0 || fairProb >= 1 {
		return 0
	}
	maxStake := rm.cfg.Bankroll * (rm.cfg.MaxStakePct / 100.0)

	if rm.cfg.StakingMode == "flat_pct" {
		stake := rm.cfg.Bankroll * (rm.cfg.FlatPct / 100.0)
		return round2(min(stake, maxStake))
	}

	// Fractional Kelly: f* = ((p * o) - 1) / (o - 1)
	edge := fairProb*odd - 1.0
	if edge <= 0 {
		return 0
	}
	fullKelly := edge / (odd - 1.0)
	fracStake := rm.cfg.Bankroll * fullKelly * rm.cfg.KellyFraction
	return round2(min(fracStake, maxStake))
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}
