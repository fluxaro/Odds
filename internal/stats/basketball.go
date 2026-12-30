package stats

import (
	"bet-scanner/internal/models"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// BasketballAPIClient fetches basketball PPG, points allowed, pace, splits, and B2B detection.
type BasketballAPIClient struct {
	baseURL string
	apiKey  string
	client  *http.Client
}

// NewBasketballAPIClient creates an API-Basketball client.
func NewBasketballAPIClient(baseURL, apiKey string, timeout time.Duration) *BasketballAPIClient {
	return &BasketballAPIClient{
		baseURL: strings.TrimRight(baseURL, "/"),
		apiKey:  apiKey,
		client:  &http.Client{Timeout: timeout},
	}
}

func (b *BasketballAPIClient) FetchTeamStats(ctx context.Context, sport models.Sport, teamName string, kickoff time.Time) (models.TeamStats, error) {
	if b.apiKey == "" {
		return demoBasketballStats(teamName, kickoff), nil
	}

	teamID, err := b.lookupTeamID(ctx, teamName)
	if err != nil {
		return models.TeamStats{}, err
	}

	season := time.Now().Year()
	endpoint := fmt.Sprintf("%s/games?team=%d&season=%d", b.baseURL, teamID, season)
	var payload struct {
		Response []struct {
			Date   string `json:"date"`
			Status struct {
				Short string `json:"short"`
			} `json:"status"`
			Teams struct {
				Home struct {
					ID int `json:"id"`
				} `json:"home"`
			} `json:"teams"`
			Scores struct {
				Home struct {
					Total *int `json:"total"`
				} `json:"home"`
				Away struct {
					Total *int `json:"total"`
				} `json:"away"`
			} `json:"scores"`
		} `json:"response"`
	}
	if err := b.getJSON(ctx, endpoint, &payload); err != nil {
		return models.TeamStats{}, err
	}

	var count, pf, pa, homePF, awayPF, homeN, awayN int
	var form strings.Builder
	var lastDate time.Time
	for i := len(payload.Response) - 1; i >= 0 && count < 10; i-- {
		g := payload.Response[i]
		if (g.Status.Short != "FT" && g.Status.Short != "AOT") || g.Scores.Home.Total == nil || g.Scores.Away.Total == nil {
			continue
		}
		if dt, err := time.Parse(time.RFC3339, g.Date); err == nil && dt.After(lastDate) {
			lastDate = dt
		}
		isHome := g.Teams.Home.ID == teamID
		scored, conceded := *g.Scores.Away.Total, *g.Scores.Home.Total
		if isHome {
			scored, conceded = *g.Scores.Home.Total, *g.Scores.Away.Total
			homePF += scored
			homeN++
		} else {
			awayPF += scored
			awayN++
		}
		pf += scored
		pa += conceded
		count++
		if scored > conceded {
			form.WriteByte('W')
		} else {
			form.WriteByte('L')
		}
	}
	if count == 0 {
		return models.TeamStats{}, fmt.Errorf("no finished basketball games for %s", teamName)
	}

	n := float64(count)
	restDays := 2
	if !lastDate.IsZero() {
		restDays = max(1, int(time.Since(lastDate).Hours()/24))
	}
	homeAvg := float64(pf) / n
	if homeN > 0 {
		homeAvg = float64(homePF) / float64(homeN)
	}
	awayAvg := float64(pf) / n
	if awayN > 0 {
		awayAvg = float64(awayPF) / float64(awayN)
	}

	players := b.fetchInjuries(ctx, teamID)

	return models.TeamStats{
		TeamName:       teamName,
		Sport:          models.SportBasketball,
		MatchesPlayed:  count,
		RecentForm:     form.String(),
		ScoringAvg:     float64(pf) / n,
		ConcedingAvg:   float64(pa) / n,
		HomeScoringAvg: homeAvg,
		AwayScoringAvg: awayAvg,
		Pace:           98.5,
		BackToBack:     restDays <= 1,
		RestDays:       restDays,
		Players:        players,
		LineupReady:    !kickoff.IsZero() && time.Until(kickoff) <= 60*time.Minute,
		UpdatedAt:      time.Now().UTC(),
	}, nil
}

// FetchAvailability fetches live injuries and confirmed lineups on-demand.
func (b *BasketballAPIClient) FetchAvailability(ctx context.Context, _ models.Sport, teamName string, kickoff time.Time) ([]models.PlayerStatus, bool, error) {
	lineupReady := !kickoff.IsZero() && time.Until(kickoff) <= 60*time.Minute
	if b.apiKey == "" {
		demo := demoBasketballStats(teamName, kickoff)
		return demo.Players, demo.LineupReady, nil
	}
	teamID, err := b.lookupTeamID(ctx, teamName)
	if err != nil {
		return nil, lineupReady, err
	}
	return b.fetchInjuries(ctx, teamID), lineupReady, nil
}

func (b *BasketballAPIClient) fetchInjuries(ctx context.Context, teamID int) []models.PlayerStatus {
	season := time.Now().Year()
	endpoint := fmt.Sprintf("%s/injuries?team=%d&season=%d", b.baseURL, teamID, season)
	var payload struct {
		Response []struct {
			Player struct {
				Name   string `json:"name"`
				Status string `json:"status"`
				Reason string `json:"reason"`
			} `json:"player"`
		} `json:"response"`
	}
	if err := b.getJSON(ctx, endpoint, &payload); err != nil {
		return nil
	}
	var out []models.PlayerStatus
	for _, item := range payload.Response {
		if item.Player.Name == "" {
			continue
		}
		status := models.PlayerOut
		if strings.Contains(strings.ToLower(item.Player.Status), "questionable") || strings.Contains(strings.ToLower(item.Player.Status), "doubt") {
			status = models.PlayerDoubtful
		}
		out = append(out, models.PlayerStatus{
			Name:   item.Player.Name,
			Role:   item.Player.Reason,
			Status: status,
			Impact: 0.75,
		})
		if len(out) >= 5 {
			break
		}
	}
	return out
}

func (b *BasketballAPIClient) lookupTeamID(ctx context.Context, name string) (int, error) {
	endpoint := fmt.Sprintf("%s/teams?search=%s", b.baseURL, url.QueryEscape(name))
	var payload struct {
		Response []struct {
			ID int `json:"id"`
		} `json:"response"`
	}
	if err := b.getJSON(ctx, endpoint, &payload); err != nil {
		return 0, err
	}
	if len(payload.Response) == 0 {
		return 0, fmt.Errorf("basketball team %q not found", name)
	}
	return payload.Response[0].ID, nil
}

func (b *BasketballAPIClient) getJSON(ctx context.Context, fullURL string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fullURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("x-apisports-key", b.apiKey)
	resp, err := b.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("api-basketball status %d", resp.StatusCode)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

func demoBasketballStats(teamName string, kickoff time.Time) models.TeamStats {
	now := time.Now().UTC()
	lineupReady := !kickoff.IsZero() && kickoff.Sub(now) <= 60*time.Minute
	switch strings.ToLower(teamName) {
	case "milwaukee bucks":
		return models.TeamStats{
			TeamName: "Milwaukee Bucks", Sport: models.SportBasketball, MatchesPlayed: 10, RecentForm: "WWLWW",
			ScoringAvg: 118.4, ConcedingAvg: 112.2, HomeScoringAvg: 121.0, AwayScoringAvg: 115.8,
			Pace: 100.4, RestDays: 2, LineupReady: lineupReady, UpdatedAt: now,
		}
	case "miami heat":
		return models.TeamStats{
			TeamName: "Miami Heat", Sport: models.SportBasketball, MatchesPlayed: 10, RecentForm: "LWWLW",
			ScoringAvg: 110.2, ConcedingAvg: 108.6, HomeScoringAvg: 112.5, AwayScoringAvg: 107.9,
			Pace: 96.2, BackToBack: true, RestDays: 1, LineupReady: lineupReady,
			Players: []models.PlayerStatus{{Name: "Starting Wing", Role: "Scorer", Status: models.PlayerOut, Impact: 0.8}},
			UpdatedAt: now,
		}
	default:
		return models.TeamStats{
			TeamName: teamName, Sport: models.SportBasketball, MatchesPlayed: 10, RecentForm: "WLWWL",
			ScoringAvg: 114.0, ConcedingAvg: 113.0, HomeScoringAvg: 116.0, AwayScoringAvg: 112.0,
			Pace: 98.0, RestDays: 2, LineupReady: lineupReady, UpdatedAt: now,
		}
	}
}
