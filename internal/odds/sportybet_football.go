package odds

import (
	"bet-scanner/internal/models"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// SportyBetFootballFetcher is a read-only public SportyBet football slate fetcher.
type SportyBetFootballFetcher struct {
	baseURL string
	client  *PoliteClient
}

// NewSportyBetFootballFetcher creates a read-only fetcher for SportyBet football events.
func NewSportyBetFootballFetcher(baseURL string, client *PoliteClient) *SportyBetFootballFetcher {
	return &SportyBetFootballFetcher{
		baseURL: strings.TrimRight(baseURL, "/"),
		client:  client,
	}
}

func (f *SportyBetFootballFetcher) FetchUpcoming(ctx context.Context, sport models.Sport, windowHours int) ([]models.MatchWithOdds, error) {
	if sport != "" && sport != models.SportFootball {
		return nil, nil
	}

	endpoint := fmt.Sprintf("%s/factsCenter/pcUpcomingEvents?sportId=sr:sport:1&marketId=1,10,11,18,29,16&pageSize=50&pageNum=1", f.baseURL)
	resp, err := f.client.Get(ctx, endpoint, map[string]string{"Accept": "application/json"})
	if err != nil {
		return nil, fmt.Errorf("sportybet football fetch failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("sportybet football returned status %d (blocked or unavailable)", resp.StatusCode)
	}

	var payload struct {
		Data struct {
			Tournaments []struct {
				Name   string `json:"name"`
				Events []struct {
					EventID         string `json:"eventId"`
					HomeTeamName    string `json:"homeTeamName"`
					AwayTeamName    string `json:"awayTeamName"`
					EstimateStart   int64  `json:"estimateStartTime"`
					Markets         []struct {
						ID        string `json:"id"`
						Desc      string `json:"desc"`
						Specifier string `json:"specifier"`
						Outcomes  []struct {
							Desc string `json:"desc"`
							Odds string `json:"odds"`
						} `json:"outcomes"`
					} `json:"markets"`
				} `json:"events"`
			} `json:"tournaments"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil, fmt.Errorf("decode sportybet football response: %w", err)
	}

	now := time.Now().UTC()
	var out []models.MatchWithOdds
	for _, tr := range payload.Data.Tournaments {
		for _, ev := range tr.Events {
			kickoff := time.UnixMilli(ev.EstimateStart).UTC()
			hoursUntil := kickoff.Sub(now).Hours()
			if hoursUntil < 0 || (windowHours > 0 && hoursUntil > float64(windowHours)) {
				continue
			}

			var mkList []models.MarketOdds
			for _, mk := range ev.Markets {
				code, line, ok := normalizeFootballMarket(mk.Desc, mk.Specifier)
				if !ok {
					continue
				}
				for _, oc := range mk.Outcomes {
					oddVal, err := strconv.ParseFloat(oc.Odds, 64)
					if err != nil || oddVal <= 1.0 {
						continue
					}
					mkList = append(mkList, models.MarketOdds{
						Code:           code,
						Selection:      oc.Desc,
						Line:           line,
						Odd:            oddVal,
						IncludesOT:     false,
						SettlementNote: "90 mins + stoppage time (excl. ET & Penalties)",
					})
				}
			}

			if len(mkList) > 0 {
				out = append(out, models.MatchWithOdds{
					Match: models.Match{
						ID:          ev.EventID,
						Sport:       models.SportFootball,
						League:      tr.Name,
						HomeTeam:    ev.HomeTeamName,
						AwayTeam:    ev.AwayTeamName,
						KickoffTime: kickoff,
					},
					Markets: mkList,
				})
			}
		}
	}
	return out, nil
}

func normalizeFootballMarket(desc, specifier string) (models.MarketCode, float64, bool) {
	d := strings.ToLower(strings.TrimSpace(desc))
	switch {
	case d == "1x2":
		return models.MarketFT1X2, 0, true
	case strings.Contains(d, "double chance"):
		return models.MarketFTDC, 0, true
	case strings.Contains(d, "draw no bet"):
		return models.MarketFTDNB, 0, true
	case strings.Contains(d, "over/under") && strings.Contains(specifier, "2.5"):
		return models.MarketFTOver25, 2.5, true
	case strings.Contains(d, "gg/ng") || strings.Contains(d, "both teams to score"):
		return models.MarketFTGG, 0, true
	case strings.Contains(d, "handicap"):
		return models.MarketFTAH, 0, true
	default:
		return "", 0, false
	}
}
