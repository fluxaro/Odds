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

// FootballAPIClient fetches football team form, goals, BTTS/O2.5, injuries, and lineups.
type FootballAPIClient struct {
	baseURL string
	apiKey  string
	client  *http.Client
}

// NewFootballAPIClient creates an API-Football client.
func NewFootballAPIClient(baseURL, apiKey string, timeout time.Duration) *FootballAPIClient {
	return &FootballAPIClient{
		baseURL: strings.TrimRight(baseURL, "/"),
		apiKey:  apiKey,
		client:  &http.Client{Timeout: timeout},
	}
}

func (f *FootballAPIClient) FetchTeamStats(ctx context.Context, sport models.Sport, teamName string, kickoff time.Time) (models.TeamStats, error) {
	if f.apiKey == "" {
		return demoFootballStats(teamName, kickoff), nil
	}

	teamID, err := f.lookupTeamID(ctx, teamName)
	if err != nil {
		return models.TeamStats{}, err
	}

	endpoint := fmt.Sprintf("%s/fixtures?team=%d&last=10&status=FT", f.baseURL, teamID)
	var payload struct {
		Response []struct {
			Fixture struct {
				Date string `json:"date"`
			} `json:"fixture"`
			Teams struct {
				Home struct {
					ID     int   `json:"id"`
					Winner *bool `json:"winner"`
				} `json:"home"`
				Away struct {
					ID     int   `json:"id"`
					Winner *bool `json:"winner"`
				} `json:"away"`
			} `json:"teams"`
			Goals struct {
				Home int `json:"home"`
				Away int `json:"away"`
			} `json:"goals"`
		} `json:"response"`
	}
	if err := f.getJSON(ctx, endpoint, &payload); err != nil {
		return models.TeamStats{}, err
	}
	if len(payload.Response) == 0 {
		return models.TeamStats{}, fmt.Errorf("no finished football matches for %s", teamName)
	}

	var gf, ga, homeGF, awayGF, homeN, awayN, bttsN, o25N int
	var form strings.Builder
	var lastDate time.Time
	for _, fx := range payload.Response {
		if dt, err := time.Parse(time.RFC3339, fx.Fixture.Date); err == nil && dt.After(lastDate) {
			lastDate = dt
		}
		isHome := fx.Teams.Home.ID == teamID
		scored, conceded := fx.Goals.Away, fx.Goals.Home
		winner := fx.Teams.Away.Winner
		if isHome {
			scored, conceded = fx.Goals.Home, fx.Goals.Away
			winner = fx.Teams.Home.Winner
			homeGF += scored
			homeN++
		} else {
			awayGF += scored
			awayN++
		}
		gf += scored
		ga += conceded
		if fx.Goals.Home > 0 && fx.Goals.Away > 0 {
			bttsN++
		}
		if fx.Goals.Home+fx.Goals.Away >= 3 {
			o25N++
		}
		switch {
		case winner != nil && *winner:
			form.WriteByte('W')
		case scored == conceded:
			form.WriteByte('D')
		default:
			form.WriteByte('L')
		}
	}

	n := float64(len(payload.Response))
	restDays := 4
	if !lastDate.IsZero() {
		restDays = max(1, int(time.Since(lastDate).Hours()/24))
	}
	homeAvg := float64(gf) / n
	if homeN > 0 {
		homeAvg = float64(homeGF) / float64(homeN)
	}
	awayAvg := float64(gf) / n
	if awayN > 0 {
		awayAvg = float64(awayGF) / float64(awayN)
	}

	lineupReady := !kickoff.IsZero() && time.Until(kickoff) <= 60*time.Minute
	players := f.fetchInjuries(ctx, teamID)
	if lineupReady {
		if confirmed := f.checkNextFixtureLineup(ctx, teamID); confirmed {
			lineupReady = true
		}
	}

	return models.TeamStats{
		TeamName:       teamName,
		Sport:          models.SportFootball,
		MatchesPlayed:  len(payload.Response),
		RecentForm:     form.String(),
		ScoringAvg:     float64(gf) / n,
		ConcedingAvg:   float64(ga) / n,
		HomeScoringAvg: homeAvg,
		AwayScoringAvg: awayAvg,
		BTTSRate:       float64(bttsN) / n,
		Over25Rate:     float64(o25N) / n,
		RestDays:       restDays,
		Players:        players,
		LineupReady:    lineupReady,
		UpdatedAt:      time.Now().UTC(),
	}, nil
}

// FetchAvailability fetches live injuries and confirmed lineups on-demand.
func (f *FootballAPIClient) FetchAvailability(ctx context.Context, _ models.Sport, teamName string, kickoff time.Time) ([]models.PlayerStatus, bool, error) {
	lineupReady := !kickoff.IsZero() && time.Until(kickoff) <= 60*time.Minute
	if f.apiKey == "" {
		demo := demoFootballStats(teamName, kickoff)
		return demo.Players, demo.LineupReady, nil
	}
	teamID, err := f.lookupTeamID(ctx, teamName)
	if err != nil {
		return nil, lineupReady, err
	}
	players := f.fetchInjuries(ctx, teamID)
	if lineupReady {
		lineupReady = f.checkNextFixtureLineup(ctx, teamID)
	}
	return players, lineupReady, nil
}

func (f *FootballAPIClient) fetchInjuries(ctx context.Context, teamID int) []models.PlayerStatus {
	season := time.Now().Year()
	endpoint := fmt.Sprintf("%s/injuries?team=%d&season=%d", f.baseURL, teamID, season)
	var payload struct {
		Response []struct {
			Player struct {
				Name   string `json:"name"`
				Type   string `json:"type"`
				Reason string `json:"reason"`
			} `json:"player"`
		} `json:"response"`
	}
	if err := f.getJSON(ctx, endpoint, &payload); err != nil {
		return nil
	}
	var out []models.PlayerStatus
	seen := make(map[string]struct{})
	for _, item := range payload.Response {
		if item.Player.Name == "" {
			continue
		}
		if _, ok := seen[item.Player.Name]; ok {
			continue
		}
		seen[item.Player.Name] = struct{}{}
		status := models.PlayerOut
		if strings.Contains(strings.ToLower(item.Player.Type), "questionable") || strings.Contains(strings.ToLower(item.Player.Reason), "doubt") {
			status = models.PlayerDoubtful
		}
		out = append(out, models.PlayerStatus{
			Name:   item.Player.Name,
			Role:   item.Player.Reason,
			Status: status,
			Impact: 0.7,
		})
		if len(out) >= 5 {
			break
		}
	}
	return out
}

func (f *FootballAPIClient) checkNextFixtureLineup(ctx context.Context, teamID int) bool {
	endpoint := fmt.Sprintf("%s/fixtures?team=%d&next=1", f.baseURL, teamID)
	var fxPayload struct {
		Response []struct {
			Fixture struct {
				ID int `json:"id"`
			} `json:"fixture"`
		} `json:"response"`
	}
	if err := f.getJSON(ctx, endpoint, &fxPayload); err != nil || len(fxPayload.Response) == 0 {
		return false
	}
	lineupURL := fmt.Sprintf("%s/fixtures/lineups?fixture=%d&team=%d", f.baseURL, fxPayload.Response[0].Fixture.ID, teamID)
	var lPayload struct {
		Response []any `json:"response"`
	}
	if err := f.getJSON(ctx, lineupURL, &lPayload); err != nil {
		return false
	}
	return len(lPayload.Response) > 0
}

func (f *FootballAPIClient) lookupTeamID(ctx context.Context, name string) (int, error) {
	endpoint := fmt.Sprintf("%s/teams?search=%s", f.baseURL, url.QueryEscape(name))
	var payload struct {
		Response []struct {
			Team struct {
				ID int `json:"id"`
			} `json:"team"`
		} `json:"response"`
	}
	if err := f.getJSON(ctx, endpoint, &payload); err != nil {
		return 0, err
	}
	if len(payload.Response) == 0 {
		return 0, fmt.Errorf("football team %q not found", name)
	}
	return payload.Response[0].Team.ID, nil
}

func (f *FootballAPIClient) getJSON(ctx context.Context, fullURL string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fullURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("x-apisports-key", f.apiKey)
	resp, err := f.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("api-football status %d", resp.StatusCode)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

func demoFootballStats(teamName string, kickoff time.Time) models.TeamStats {
	now := time.Now().UTC()
	lineupReady := !kickoff.IsZero() && kickoff.Sub(now) <= 60*time.Minute
	switch strings.ToLower(teamName) {
	case "arsenal":
		return models.TeamStats{
			TeamName: "Arsenal", Sport: models.SportFootball, MatchesPlayed: 10, RecentForm: "WWWDW",
			ScoringAvg: 2.2, ConcedingAvg: 0.8, HomeScoringAvg: 2.5, AwayScoringAvg: 1.9,
			BTTSRate: 0.50, Over25Rate: 0.70, RestDays: 5, LineupReady: lineupReady, UpdatedAt: now,
		}
	case "chelsea":
		return models.TeamStats{
			TeamName: "Chelsea", Sport: models.SportFootball, MatchesPlayed: 10, RecentForm: "WDLWW",
			ScoringAvg: 1.8, ConcedingAvg: 1.3, HomeScoringAvg: 2.0, AwayScoringAvg: 1.6,
			BTTSRate: 0.75, Over25Rate: 0.75, RestDays: 4, LineupReady: lineupReady, UpdatedAt: now,
		}
	case "lyon", "monaco":
		return models.TeamStats{
			TeamName: teamName, Sport: models.SportFootball, MatchesPlayed: 10, RecentForm: "WLWDW",
			ScoringAvg: 1.9, ConcedingAvg: 1.4, HomeScoringAvg: 2.1, AwayScoringAvg: 1.7,
			BTTSRate: 0.75, Over25Rate: 0.80, RestDays: 4, LineupReady: lineupReady, UpdatedAt: now,
		}
	default:
		return models.TeamStats{
			TeamName: teamName, Sport: models.SportFootball, MatchesPlayed: 8, RecentForm: "WDLWL",
			ScoringAvg: 1.5, ConcedingAvg: 1.2, HomeScoringAvg: 1.7, AwayScoringAvg: 1.3,
			BTTSRate: 0.55, Over25Rate: 0.55, RestDays: 4, LineupReady: lineupReady, UpdatedAt: now,
		}
	}
}
