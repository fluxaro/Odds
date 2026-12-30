package engine

import (
	"bet-scanner/internal/models"
	"fmt"
	"sort"
)

// RankedScanResult holds the top 1..10 picks, stakes, and parlay probability warning.
type RankedScanResult struct {
	Picks               []models.Recommendation `json:"picks"`
	CombinedProbability float64                 `json:"combined_probability"`
	CombinedOdd         float64                 `json:"combined_odd"`
	ParlayWarning       string                  `json:"parlay_warning,omitempty"`
}

// RankAndSize filters PLAY picks, sorts by score descending, enforces maxPicks (1..10),
// applies RiskManager stake sizing, and computes combined multi-leg probability.
func RankAndSize(recs []models.Recommendation, rm *RiskManager, maxPicks, todayBets int, todayPnL float64) RankedScanResult {
	if maxPicks < 1 {
		maxPicks = 1
	}
	if maxPicks > 10 {
		maxPicks = 10
	}

	var plays []models.Recommendation
	for _, r := range recs {
		if r.Status == models.VerdictPlay {
			plays = append(plays, r)
		}
	}

	sort.SliceStable(plays, func(i, j int) bool {
		return plays[i].Score > plays[j].Score
	})

	var selected []models.Recommendation
	betsUsed := todayBets
	for _, p := range plays {
		if len(selected) >= maxPicks {
			break
		}
		ok, reason := rm.CanPlaceBet(betsUsed, todayPnL, p.Market.Odd)
		if !ok {
			p.Status = models.VerdictSkip
			p.Reasons = append(p.Reasons, "RiskManager blocked: "+reason)
			continue
		}
		stake := rm.CalculateStake(p.FairProbability, p.Market.Odd)
		if stake <= 0 {
			continue
		}
		p.Stake = stake
		selected = append(selected, p)
		betsUsed++
	}

	res := RankedScanResult{Picks: selected}
	if len(selected) > 0 {
		combProb := 1.0
		combOdd := 1.0
		for _, p := range selected {
			combProb *= p.FairProbability
			combOdd *= p.Market.Odd
		}
		res.CombinedProbability = round4(combProb)
		res.CombinedOdd = round2(combOdd)
		if len(selected) > 1 {
			res.ParlayWarning = fmt.Sprintf("Combining %d picks into one slip drops combined win probability to %.1f%% (combined odd %.2f). Singles are safer.", len(selected), combProb*100, combOdd)
		}
	}
	return res
}
