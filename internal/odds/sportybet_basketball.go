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

// SportyBetBasketballFetcher is a read-only public SportyBet basketball slate fetcher.
type SportyBetBasketballFetcher struct {
	baseURL string
	client  *PoliteClient
}

// NewSportyBetBasketballFetcher creates a read-only fetcher for SportyBet basketball events.
func NewSportyBetBasketballFetcher(baseURL string, client *PoliteClient) *SportyBetBasketballFetcher {
	return &SportyBetBasketballFetcher{
		baseURL: strings.TrimRight(baseURL, "/"),
		client:  client,
	}
}

func (f *SportyBetBasketballFetcher) FetchUpcoming(ctx context.Context, sport models.Sport, windowHours int) ([]models.MatchWithOdds, error) {
	if sport != "" && sport != models.SportBasketball {
		return nil, nil
	}

	endpoint := fmt.Sprintf("%s/factsCenter/pcUpcomingEvents?sportId=sr:sport:2&marketId=219,223,225&pageSize=50&pageNum=1", f.baseURL)
	resp, err := f.client.Get(ctx, endpoint, map[string]string{"Accept": "application/json"})
	if err != nil {
		return nil, fmt.Errorf("sportybet basketball fetch failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("sportybet basketball returned status %d (blocked or unavailable)", resp.StatusCode)
	}

	var payload struct {
		Data struct {
			Tournaments []struct {
				Name   string `json:"name"`
				Events []struct {
					EventID       string `json:"eventId"`
					HomeTeamName  string `json:"homeTeamName"`
					AwayTeamName  string `json:"awayTeamName"`
					EstimateStart int64  `json:"estimateStartTime"`
					Markets       []struct {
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
		return nil, fmt.Errorf("decode sportybet basketball response: %w", err)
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
				code, inclOT, line, ok := normalizeBasketballMarket(mk.Desc, mk.Specifier)
				if !ok || !inclOT {
					// Keep regulation-only markets separated; only emit Incl. OT markets for BB_*_OT constants.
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
						IncludesOT:     true,
						SettlementNote: "Including Overtime",
					})
				}
			}

			if len(mkList) > 0 {
				out = append(out, models.MatchWithOdds{
					Match: models.Match{
						ID:          ev.EventID,
						Sport:       models.SportBasketball,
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

func normalizeBasketballMarket(desc, specifier string) (code models.MarketCode, inclOT bool, line float64, ok bool) {
	d := strings.ToLower(strings.TrimSpace(desc))
	// Explicitly exclude regulation-only markets from Incl. OT constants.
	if strings.Contains(d, "excl") || strings.Contains(d, "1x2") || strings.Contains(d, "quarter") || strings.Contains(d, "half") {
		return "", false, 0, false
	}

	line = extractSpecifierFloat(specifier)
	switch {
	case strings.Contains(d, "winner") || strings.Contains(d, "moneyline"):
		return models.MarketBBWinnerOT, true, 0, true
	case strings.Contains(d, "handicap") || strings.Contains(d, "spread"):
		return models.MarketBBSpreadOT, true, line, true
	case strings.Contains(d, "total"):
		return models.MarketBBTotalOT, true, line, true
	default:
		return "", false, 0, false
	}
}

func extractSpecifierFloat(spec string) float64 {
	_, val, ok := strings.Cut(spec, "=")
	if !ok {
		return 0
	}
	f, err := strconv.ParseFloat(strings.TrimSpace(val), 64)
	if err != nil {
		return 0
	}
	return f
}
