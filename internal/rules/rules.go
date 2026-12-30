package rules

import (
	"bet-scanner/internal/models"
	"fmt"
	"os"

	"gopkg.in/yaml.v3"
)

// RuleSet defines risk limits, data guards, and sport-specific rules.
type RuleSet struct {
	Risk            RiskConfig       `yaml:"risk"`
	Guards          GuardsConfig     `yaml:"guards"`
	FootballRules   []FootballRule   `yaml:"football_rules"`
	BasketballRules []BasketballRule `yaml:"basketball_rules"`
}

type RiskConfig struct {
	Bankroll         float64 `yaml:"bankroll"`
	StakingMode      string  `yaml:"staking_mode"` // "flat_pct" or "kelly_fraction"
	FlatPct          float64 `yaml:"flat_pct"`
	KellyFraction    float64 `yaml:"kelly_fraction"`
	MaxStakePct      float64 `yaml:"max_stake_pct"`
	DailyStopLossPct float64 `yaml:"daily_stop_loss_pct"`
	MaxBetsPerDay    int     `yaml:"max_bets_per_day"`
	MinOdds          float64 `yaml:"min_odds"`
	MaxOdds          float64 `yaml:"max_odds"`
	MaxPicks         int     `yaml:"max_picks"`
}

type GuardsConfig struct {
	MinRecentGames      int     `yaml:"min_recent_games"`
	MaxDataAgeHours     float64 `yaml:"max_data_age_hours"`
	SkipFriendlies      bool    `yaml:"skip_friendlies"`
	KeyPlayerOutPenalty float64 `yaml:"key_player_out_penalty"`
}

type FootballRule struct {
	Name               string            `yaml:"name"`
	Market             models.MarketCode `yaml:"market"`
	MinOdd             float64           `yaml:"min_odd"`
	MinCombinedScoring float64           `yaml:"min_combined_scoring"`
	MinOver25Rate      float64           `yaml:"min_over25_rate"`
	MinBTTSRate        float64           `yaml:"min_btts_rate"`
	MinTeamScoring     float64           `yaml:"min_team_scoring"`
	MinScoringDiff     float64           `yaml:"min_scoring_diff"`
}

type BasketballRule struct {
	Name           string            `yaml:"name"`
	Market         models.MarketCode `yaml:"market"`
	MinOdd         float64           `yaml:"min_odd"`
	MinCombinedPPG float64           `yaml:"min_combined_ppg"`
	MinPace        float64           `yaml:"min_pace"`
	MinPPGDiff     float64           `yaml:"min_ppg_diff"`
}

// Load reads and strictly validates a rules YAML file.
func Load(path string) (RuleSet, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return RuleSet{}, fmt.Errorf("read rules %s: %w", path, err)
	}
	var rs RuleSet
	if err := yaml.Unmarshal(data, &rs); err != nil {
		return RuleSet{}, fmt.Errorf("parse rules %s: %w", path, err)
	}
	if err := rs.Validate(); err != nil {
		return RuleSet{}, err
	}
	return rs, nil
}

// Validate enforces strict bounds on all risk, guard, and market rule fields.
func (r RuleSet) Validate() error {
	if r.Risk.Bankroll <= 0 {
		return fmt.Errorf("risk.bankroll must be > 0, got %v", r.Risk.Bankroll)
	}
	if r.Risk.StakingMode != "flat_pct" && r.Risk.StakingMode != "kelly_fraction" {
		return fmt.Errorf("risk.staking_mode must be flat_pct or kelly_fraction, got %q", r.Risk.StakingMode)
	}
	if r.Risk.MaxStakePct <= 0 || r.Risk.MaxStakePct > 25 {
		return fmt.Errorf("risk.max_stake_pct must be in (0, 25], got %v", r.Risk.MaxStakePct)
	}
	if r.Risk.StakingMode == "flat_pct" && (r.Risk.FlatPct <= 0 || r.Risk.FlatPct > r.Risk.MaxStakePct) {
		return fmt.Errorf("risk.flat_pct must be in (0, max_stake_pct], got %v", r.Risk.FlatPct)
	}
	if r.Risk.StakingMode == "kelly_fraction" && (r.Risk.KellyFraction <= 0 || r.Risk.KellyFraction > 1) {
		return fmt.Errorf("risk.kelly_fraction must be in (0, 1], got %v", r.Risk.KellyFraction)
	}
	if r.Risk.DailyStopLossPct <= 0 || r.Risk.DailyStopLossPct > 100 {
		return fmt.Errorf("risk.daily_stop_loss_pct must be in (0, 100], got %v", r.Risk.DailyStopLossPct)
	}
	if r.Risk.MaxBetsPerDay < 1 {
		return fmt.Errorf("risk.max_bets_per_day must be >= 1, got %d", r.Risk.MaxBetsPerDay)
	}
	if r.Risk.MinOdds <= 1.0 {
		return fmt.Errorf("risk.min_odds must be > 1.0, got %v", r.Risk.MinOdds)
	}
	if r.Risk.MaxOdds <= r.Risk.MinOdds {
		return fmt.Errorf("risk.max_odds (%v) must be > risk.min_odds (%v)", r.Risk.MaxOdds, r.Risk.MinOdds)
	}
	if r.Risk.MaxPicks < 1 || r.Risk.MaxPicks > 10 {
		return fmt.Errorf("risk.max_picks must be between 1 and 10, got %d", r.Risk.MaxPicks)
	}
	if r.Guards.MinRecentGames < 1 {
		return fmt.Errorf("guards.min_recent_games must be >= 1, got %d", r.Guards.MinRecentGames)
	}
	if r.Guards.MaxDataAgeHours <= 0 {
		return fmt.Errorf("guards.max_data_age_hours must be > 0, got %v", r.Guards.MaxDataAgeHours)
	}
	if r.Guards.KeyPlayerOutPenalty < 0 || r.Guards.KeyPlayerOutPenalty > 0.5 {
		return fmt.Errorf("guards.key_player_out_penalty must be in [0, 0.5], got %v", r.Guards.KeyPlayerOutPenalty)
	}
	for i, fr := range r.FootballRules {
		if !models.IsValidMarketCode(fr.Market) {
			return fmt.Errorf("football_rules[%d]: unknown SportyBet market code %q", i, fr.Market)
		}
		if fr.MinOdd <= 1.0 {
			return fmt.Errorf("football_rules[%d]: min_odd must be > 1.0", i)
		}
	}
	for i, br := range r.BasketballRules {
		if !models.IsValidMarketCode(br.Market) {
			return fmt.Errorf("basketball_rules[%d]: unknown SportyBet market code %q", i, br.Market)
		}
		if br.MinOdd <= 1.0 {
			return fmt.Errorf("basketball_rules[%d]: min_odd must be > 1.0", i)
		}
	}
	return nil
}
