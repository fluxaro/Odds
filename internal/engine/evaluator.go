package engine

import (
	"bet-scanner/internal/models"
	"bet-scanner/internal/rules"
	"fmt"
	"math"
	"time"
)

// EvaluateMatch checks guards first, then evaluates all configured rules for the match's sport.
func EvaluateMatch(rs rules.RuleSet, match models.MatchWithOdds, home, away models.TeamStats, now time.Time) []models.Recommendation {
	if now.IsZero() {
		now = time.Now().UTC()
	}

	guardStatus, guardReasons := checkGuards(rs.Guards, match.Match, home, away, now)

	marketMap := make(map[models.MarketCode]models.MarketOdds)
	for _, mk := range match.Markets {
		if existing, ok := marketMap[mk.Code]; !ok || mk.Odd > existing.Odd {
			marketMap[mk.Code] = mk
		}
	}

	var recs []models.Recommendation
	if match.Match.Sport == models.SportFootball {
		for _, rule := range rs.FootballRules {
			mk, ok := marketMap[rule.Market]
			if !ok {
				continue
			}
			recs = append(recs, evalFootballRule(rs.Guards, rule, match.Match, mk, home, away, guardStatus, guardReasons))
		}
	} else if match.Match.Sport == models.SportBasketball {
		for _, rule := range rs.BasketballRules {
			mk, ok := marketMap[rule.Market]
			if !ok {
				continue
			}
			recs = append(recs, evalBasketballRule(rs.Guards, rule, match.Match, mk, home, away, guardStatus, guardReasons))
		}
	}
	return recs
}

func checkGuards(g rules.GuardsConfig, m models.Match, home, away models.TeamStats, now time.Time) (models.Verdict, []string) {
	if g.SkipFriendlies && m.IsFriendly {
		return models.VerdictSkip, []string{"Guard failed: friendly match skipped"}
	}
	if home.MatchesPlayed < g.MinRecentGames || away.MatchesPlayed < g.MinRecentGames {
		return models.VerdictSkip, []string{fmt.Sprintf("Guard failed: fewer than %d recent games (%d/%d)", g.MinRecentGames, home.MatchesPlayed, away.MatchesPlayed)}
	}
	if home.IsStale(now, g.MaxDataAgeHours) || away.IsStale(now, g.MaxDataAgeHours) {
		return models.VerdictWatch, []string{fmt.Sprintf("Guard warning: stats older than %.1fh (downgraded to WATCH)", g.MaxDataAgeHours)}
	}
	return models.VerdictPlay, nil
}

func evalFootballRule(g rules.GuardsConfig, rule rules.FootballRule, m models.Match, mk models.MarketOdds, home, away models.TeamStats, guardStatus models.Verdict, guardReasons []string) models.Recommendation {
	reasons := append([]string{}, guardReasons...)
	outPenalty := float64(home.KeyPlayersOutCount()+away.KeyPlayersOutCount()) * g.KeyPlayerOutPenalty

	homeAtk := (home.HomeScoringAvg*0.6 + home.ScoringAvg*0.4) * max(0.5, 1.0-float64(home.KeyPlayersOutCount())*g.KeyPlayerOutPenalty)
	awayAtk := (away.AwayScoringAvg*0.6 + away.ScoringAvg*0.4) * max(0.5, 1.0-float64(away.KeyPlayersOutCount())*g.KeyPlayerOutPenalty)
	combinedScoring := homeAtk + awayAtk
	scoringDiff := homeAtk - awayAtk

	passed := guardStatus == models.VerdictPlay
	var fairProb float64

	if mk.Odd < rule.MinOdd {
		passed = false
		reasons = append(reasons, fmt.Sprintf("%s: odd %.2f < rule min_odd %.2f", rule.Name, mk.Odd, rule.MinOdd))
	}

	switch rule.Market {
	case models.MarketFTOver25:
		avgO25 := (home.Over25Rate + away.Over25Rate) / 2.0
		fairProb = clamp(0.30+avgO25*0.45+(combinedScoring-2.5)*0.08, 0.15, 0.85)
		if combinedScoring < rule.MinCombinedScoring {
			passed = false
			reasons = append(reasons, fmt.Sprintf("Combined scoring %.2f < %.2f", combinedScoring, rule.MinCombinedScoring))
		}
		if avgO25 < rule.MinOver25Rate {
			passed = false
			reasons = append(reasons, fmt.Sprintf("Avg Over 2.5 rate %.0f%% < %.0f%%", avgO25*100, rule.MinOver25Rate*100))
		}
	case models.MarketFTGG:
		avgBTTS := (home.BTTSRate + away.BTTSRate) / 2.0
		fairProb = clamp(0.28+avgBTTS*0.50, 0.15, 0.85)
		if avgBTTS < rule.MinBTTSRate {
			passed = false
			reasons = append(reasons, fmt.Sprintf("Avg BTTS rate %.0f%% < %.0f%%", avgBTTS*100, rule.MinBTTSRate*100))
		}
		if homeAtk < rule.MinTeamScoring || awayAtk < rule.MinTeamScoring {
			passed = false
			reasons = append(reasons, fmt.Sprintf("Team scoring (%.2f / %.2f) < %.2f", homeAtk, awayAtk, rule.MinTeamScoring))
		}
	case models.MarketFTDNB:
		fairProb = clamp(0.50+scoringDiff*0.18-outPenalty*0.2, 0.20, 0.85)
		if scoringDiff < rule.MinScoringDiff {
			passed = false
			reasons = append(reasons, fmt.Sprintf("Scoring diff %.2f < %.2f", scoringDiff, rule.MinScoringDiff))
		}
	case models.MarketFTDC:
		fairProb = clamp(0.62+scoringDiff*0.14-outPenalty*0.15, 0.25, 0.90)
		if scoringDiff < rule.MinScoringDiff {
			passed = false
			reasons = append(reasons, fmt.Sprintf("Scoring diff %.2f < %.2f", scoringDiff, rule.MinScoringDiff))
		}
	default:
		fairProb = clamp(0.50+scoringDiff*0.12, 0.20, 0.85)
	}

	edge := fairProb*mk.Odd - 1.0
	if edge <= 0 {
		passed = false
		reasons = append(reasons, fmt.Sprintf("No positive edge (fair %.1f%% vs odd %.2f -> %.1f%%)", fairProb*100, mk.Odd, edge*100))
	} else if passed {
		reasons = append(reasons, fmt.Sprintf("Passed %s: fair %.1f%%, edge +%.1f%%", rule.Name, fairProb*100, edge*100))
	}

	verdict := guardStatus
	if guardStatus == models.VerdictPlay && !passed {
		verdict = models.VerdictSkip
	}

	return models.Recommendation{
		Match:              m,
		Market:             mk,
		Score:              round4(edge*100 + fairProb*10),
		FairProbability:    round4(fairProb),
		Edge:               round4(edge),
		ImpliedProbability: round4(mk.ImpliedProbability()),
		Reasons:            reasons,
		Status:             verdict,
	}
}

func evalBasketballRule(g rules.GuardsConfig, rule rules.BasketballRule, m models.Match, mk models.MarketOdds, home, away models.TeamStats, guardStatus models.Verdict, guardReasons []string) models.Recommendation {
	reasons := append([]string{}, guardReasons...)

	homeAdj := float64(home.KeyPlayersOutCount()) * g.KeyPlayerOutPenalty * 10.0
	awayAdj := float64(away.KeyPlayersOutCount()) * g.KeyPlayerOutPenalty * 10.0
	if home.BackToBack {
		homeAdj += 2.5
	}
	if away.BackToBack {
		awayAdj += 2.5
	}

	expHome := (home.HomeScoringAvg+away.ConcedingAvg)/2.0 - homeAdj
	expAway := (away.AwayScoringAvg+home.ConcedingAvg)/2.0 - awayAdj
	combinedPPG := expHome + expAway
	ppgDiff := expHome - expAway
	avgPace := (home.Pace + away.Pace) / 2.0

	passed := guardStatus == models.VerdictPlay
	var fairProb float64

	if mk.Odd < rule.MinOdd {
		passed = false
		reasons = append(reasons, fmt.Sprintf("%s: odd %.2f < rule min_odd %.2f", rule.Name, mk.Odd, rule.MinOdd))
	}

	switch rule.Market {
	case models.MarketBBTotalOT:
		line := mk.Line
		if line <= 0 {
			line = combinedPPG
		}
		fairProb = clamp(1.0/(1.0+math.Exp(-(combinedPPG-line)/8.0)), 0.20, 0.85)
		if combinedPPG < rule.MinCombinedPPG {
			passed = false
			reasons = append(reasons, fmt.Sprintf("Projected combined PPG %.1f < %.1f", combinedPPG, rule.MinCombinedPPG))
		}
		if avgPace < rule.MinPace {
			passed = false
			reasons = append(reasons, fmt.Sprintf("Avg pace %.1f < %.1f", avgPace, rule.MinPace))
		}
	case models.MarketBBSpreadOT:
		spread := mk.Line // e.g. -4.5 for home
		fairProb = clamp(1.0/(1.0+math.Exp(-(ppgDiff+spread)/7.5)), 0.20, 0.85)
		if ppgDiff < rule.MinPPGDiff {
			passed = false
			reasons = append(reasons, fmt.Sprintf("Projected PPG diff %.1f < %.1f", ppgDiff, rule.MinPPGDiff))
		}
	default:
		fairProb = clamp(1.0/(1.0+math.Exp(-ppgDiff/7.0)), 0.20, 0.85)
	}

	edge := fairProb*mk.Odd - 1.0
	if edge <= 0 {
		passed = false
		reasons = append(reasons, fmt.Sprintf("No positive edge (fair %.1f%% vs odd %.2f -> %.1f%%)", fairProb*100, mk.Odd, edge*100))
	} else if passed {
		reasons = append(reasons, fmt.Sprintf("Passed %s: fair %.1f%%, edge +%.1f%%", rule.Name, fairProb*100, edge*100))
	}

	verdict := guardStatus
	if guardStatus == models.VerdictPlay && !passed {
		verdict = models.VerdictSkip
	}

	return models.Recommendation{
		Match:              m,
		Market:             mk,
		Score:              round4(edge*100 + fairProb*10),
		FairProbability:    round4(fairProb),
		Edge:               round4(edge),
		ImpliedProbability: round4(mk.ImpliedProbability()),
		Reasons:            reasons,
		Status:             verdict,
	}
}

func clamp(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func round4(v float64) float64 {
	return math.Round(v*10000) / 10000
}
