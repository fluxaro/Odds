package models

import (
	"slices"
	"time"
)

// Sport represents a supported sport.
type Sport string

const (
	SportFootball   Sport = "football"
	SportBasketball Sport = "basketball"
)

// MarketCode represents normalized SportyBet market identifiers.
type MarketCode string

const (
	MarketFT1X2      MarketCode = "FT_1X2"
	MarketFTDC       MarketCode = "FT_DC"
	MarketFTDNB      MarketCode = "FT_DNB"
	MarketFTOver25   MarketCode = "FT_OVER_2_5"
	MarketFTGG       MarketCode = "FT_GG"
	MarketFTAH       MarketCode = "FT_AH"
	MarketBBWinnerOT MarketCode = "BB_WINNER_OT"
	MarketBBSpreadOT MarketCode = "BB_SPREAD_OT"
	MarketBBTotalOT  MarketCode = "BB_TOTAL_OT"
)

var validMarketCodes = []MarketCode{
	MarketFT1X2,
	MarketFTDC,
	MarketFTDNB,
	MarketFTOver25,
	MarketFTGG,
	MarketFTAH,
	MarketBBWinnerOT,
	MarketBBSpreadOT,
	MarketBBTotalOT,
}

// IsValidMarketCode reports whether code is a recognized SportyBet market constant.
func IsValidMarketCode(code MarketCode) bool {
	return slices.Contains(validMarketCodes, code)
}

// IsValidSport reports whether s is a supported sport.
func IsValidSport(s Sport) bool {
	return s == SportFootball || s == SportBasketball
}

// Match represents an upcoming fixture.
type Match struct {
	ID          string    `json:"id"`
	Sport       Sport     `json:"sport"`
	League      string    `json:"league"`
	IsFriendly  bool      `json:"is_friendly,omitempty"`
	HomeTeam    string    `json:"home_team"`
	AwayTeam    string    `json:"away_team"`
	KickoffTime time.Time `json:"kickoff_time"`
}

// MarketOdds represents a specific SportyBet market selection and odd.
type MarketOdds struct {
	Code           MarketCode `json:"code"`
	Selection      string     `json:"selection,omitempty"` // e.g., "1", "1X", "Over", "Home"
	Line           float64    `json:"line,omitempty"`      // e.g., 2.5, -3.5, 220.5
	Odd            float64    `json:"odd"`
	IncludesOT     bool       `json:"includes_ot,omitempty"`
	SettlementNote string     `json:"settlement_note,omitempty"`
}

// ImpliedProbability returns 1 / Odd when Odd > 1.0, otherwise 0.
func (m MarketOdds) ImpliedProbability() float64 {
	if m.Odd <= 1.0 {
		return 0
	}
	return 1.0 / m.Odd
}

// MatchWithOdds pairs a Match with its available SportyBet markets.
type MatchWithOdds struct {
	Match   Match        `json:"match"`
	Markets []MarketOdds `json:"markets"`
}

// PlayerAvailability represents a player's injury/suspension status.
type PlayerAvailability string

const (
	PlayerFit      PlayerAvailability = "FIT"
	PlayerDoubtful PlayerAvailability = "DOUBTFUL"
	PlayerOut      PlayerAvailability = "OUT"
)

// PlayerStatus describes a key player's availability.
type PlayerStatus struct {
	Name   string             `json:"name"`
	Role   string             `json:"role"`
	Status PlayerAvailability `json:"status"`
	Impact float64            `json:"impact,omitempty"` // 0.0..1.0 importance weight
}

// TeamStats holds normalized recent form, splits, and availability for a team.
type TeamStats struct {
	TeamName       string         `json:"team_name"`
	Sport          Sport          `json:"sport"`
	MatchesPlayed  int            `json:"matches_played"`
	RecentForm     string         `json:"recent_form"`
	ScoringAvg     float64        `json:"scoring_avg"`
	ConcedingAvg   float64        `json:"conceding_avg"`
	HomeScoringAvg float64        `json:"home_scoring_avg"`
	AwayScoringAvg float64        `json:"away_scoring_avg"`
	BTTSRate       float64        `json:"btts_rate,omitempty"`
	Over25Rate     float64        `json:"over25_rate,omitempty"`
	Pace           float64        `json:"pace,omitempty"`
	BackToBack     bool           `json:"back_to_back,omitempty"`
	RestDays       int            `json:"rest_days"`
	Players        []PlayerStatus `json:"players,omitempty"`
	LineupReady    bool           `json:"lineup_ready,omitempty"`
	UpdatedAt      time.Time      `json:"updated_at"`
}

// IsStale reports whether TeamStats is older than maxAgeHours.
func (t TeamStats) IsStale(now time.Time, maxAgeHours float64) bool {
	if t.UpdatedAt.IsZero() {
		return true
	}
	return now.Sub(t.UpdatedAt).Hours() > maxAgeHours
}

// KeyPlayersOutCount returns the number of players with status OUT.
func (t TeamStats) KeyPlayersOutCount() int {
	n := 0
	for _, p := range t.Players {
		if p.Status == PlayerOut {
			n++
		}
	}
	return n
}

// Verdict represents the final recommendation status.
type Verdict string

const (
	VerdictPlay  Verdict = "PLAY"
	VerdictWatch Verdict = "WATCH"
	VerdictSkip  Verdict = "SKIP"
)

// PickResult represents settlement status for paper-trading & ROI tracking.
type PickResult string

const (
	ResultPending PickResult = "PENDING"
	ResultWon     PickResult = "WON"
	ResultLost    PickResult = "LOST"
	ResultVoid    PickResult = "VOID"
)

// Recommendation is the engine's output for a single match + market.
type Recommendation struct {
	Match              Match      `json:"match"`
	Market             MarketOdds `json:"market"`
	Score              float64    `json:"score"`
	FairProbability    float64    `json:"fair_probability"`
	Edge               float64    `json:"edge"`
	ImpliedProbability float64    `json:"implied_probability"`
	Stake              float64    `json:"stake"`
	Reasons            []string   `json:"reasons"`
	Status             Verdict    `json:"status"`
}
