package rules

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadExampleRulesValid(t *testing.T) {
	rs, err := Load(filepath.Join("..", "..", "configs", "rules.example.yaml"))
	if err != nil {
		t.Fatalf("expected rules.example.yaml to be valid, got: %v", err)
	}
	if len(rs.FootballRules) == 0 || len(rs.BasketballRules) == 0 {
		t.Fatal("expected sample football and basketball rules")
	}
}

func TestValidateRejectsInvalidConfigs(t *testing.T) {
	base := RuleSet{
		Risk: RiskConfig{
			Bankroll:         1000,
			StakingMode:      "kelly_fraction",
			KellyFraction:    0.25,
			MaxStakePct:      3,
			DailyStopLossPct: 8,
			MaxBetsPerDay:    5,
			MinOdds:          1.3,
			MaxOdds:          3.5,
			MaxPicks:         5,
		},
		Guards: GuardsConfig{
			MinRecentGames:      5,
			MaxDataAgeHours:     2,
			KeyPlayerOutPenalty: 0.1,
		},
	}

	cases := []struct {
		name   string
		mutate func(*RuleSet)
	}{
		{"negative bankroll", func(r *RuleSet) { r.Risk.Bankroll = -100 }},
		{"max_picks too low", func(r *RuleSet) { r.Risk.MaxPicks = 0 }},
		{"max_picks too high", func(r *RuleSet) { r.Risk.MaxPicks = 11 }},
		{"min_odds >= max_odds", func(r *RuleSet) { r.Risk.MinOdds = 3.5; r.Risk.MaxOdds = 3.5 }},
		{"unknown market code", func(r *RuleSet) {
			r.FootballRules = []FootballRule{{Name: "Bad", Market: "BAD_CODE", MinOdd: 1.5}}
		}},
		{"bad staking mode", func(r *RuleSet) { r.Risk.StakingMode = "martingale" }},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cp := base
			tc.mutate(&cp)
			if err := cp.Validate(); err == nil {
				t.Fatalf("expected validation error for %s", tc.name)
			}
		})
	}

	// Ensure Load returns error on missing file
	if _, err := Load(filepath.Join(os.TempDir(), "nonexistent-rules.yaml")); err == nil {
		t.Fatal("expected error for missing file")
	}
}
