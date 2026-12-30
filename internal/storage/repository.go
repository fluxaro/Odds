package storage

import (
	"bet-scanner/internal/models"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// PickRecord represents a persisted pick row for ROI tracking.
type PickRecord struct {
	ID         int64
	ScanRunID  int64
	MatchID    string
	MatchLabel string
	Sport      models.Sport
	Market     models.MarketCode
	Odd        float64
	Stake      float64
	Verdict    models.Verdict
	Reasons    []string
	Result     models.PickResult
	Profit     float64
	CreatedAt  time.Time
}

// Repository provides SQLite-backed caching and pick persistence.
type Repository struct {
	db *sql.DB
}

// NewRepository wraps an initialized *sql.DB.
func NewRepository(db *sql.DB) *Repository {
	return &Repository{db: db}
}

// GetTeamStats returns cached TeamStats if present and within ttl.
func (r *Repository) GetTeamStats(ctx context.Context, team string, sport models.Sport, ttl time.Duration) (models.TeamStats, bool, error) {
	var payload string
	var updatedAt time.Time
	err := r.db.QueryRowContext(
		ctx,
		`SELECT payload_json, updated_at FROM team_stats_cache WHERE team = ? AND sport = ?`,
		strings.ToLower(strings.TrimSpace(team)), string(sport),
	).Scan(&payload, &updatedAt)
	if err == sql.ErrNoRows {
		return models.TeamStats{}, false, nil
	}
	if err != nil {
		return models.TeamStats{}, false, err
	}
	if ttl > 0 && time.Since(updatedAt) > ttl {
		return models.TeamStats{}, false, nil
	}
	var stats models.TeamStats
	if err := json.Unmarshal([]byte(payload), &stats); err != nil {
		return models.TeamStats{}, false, err
	}
	return stats, true, nil
}

// SetTeamStats upserts a TeamStats entry into the cache.
func (r *Repository) SetTeamStats(ctx context.Context, stats models.TeamStats) error {
	raw, err := json.Marshal(stats)
	if err != nil {
		return err
	}
	ts := stats.UpdatedAt
	if ts.IsZero() {
		ts = time.Now().UTC()
	}
	_, err = r.db.ExecContext(
		ctx,
		`INSERT INTO team_stats_cache (team, sport, payload_json, updated_at)
		 VALUES (?, ?, ?, ?)
		 ON CONFLICT(team, sport) DO UPDATE SET payload_json = excluded.payload_json, updated_at = excluded.updated_at`,
		strings.ToLower(strings.TrimSpace(stats.TeamName)), string(stats.Sport), string(raw), ts.UTC(),
	)
	return err
}

// RecordScanRun inserts a scan_runs row and returns its ID.
func (r *Repository) RecordScanRun(ctx context.Context, sport models.Sport, limit int) (int64, error) {
	res, err := r.db.ExecContext(
		ctx,
		`INSERT INTO scan_runs (timestamp, sport, pick_limit) VALUES (?, ?, ?)`,
		time.Now().UTC(), string(sport), limit,
	)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// LogPick stores a Recommendation in the picks table and returns its ID.
func (r *Repository) LogPick(ctx context.Context, scanRunID int64, rec models.Recommendation) (int64, error) {
	reasonsRaw, err := json.Marshal(rec.Reasons)
	if err != nil {
		return 0, err
	}
	label := fmt.Sprintf("%s vs %s", rec.Match.HomeTeam, rec.Match.AwayTeam)
	res, err := r.db.ExecContext(
		ctx,
		`INSERT INTO picks (scan_run_id, match_id, match_label, sport, market, odd, stake, verdict, reasons_json, result, profit, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, ?)`,
		scanRunID, rec.Match.ID, label, string(rec.Match.Sport), string(rec.Market.Code),
		rec.Market.Odd, rec.Stake, string(rec.Status), string(reasonsRaw), string(models.ResultPending), time.Now().UTC(),
	)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// GetTodayStats returns count of PLAY bets and realized PnL created today (UTC).
func (r *Repository) GetTodayStats(ctx context.Context, now time.Time) (bets int, pnl float64, err error) {
	startOfDay := time.Date(now.UTC().Year(), now.UTC().Month(), now.UTC().Day(), 0, 0, 0, 0, time.UTC)
	err = r.db.QueryRowContext(
		ctx,
		`SELECT COUNT(*), COALESCE(SUM(profit), 0) FROM picks WHERE verdict = 'PLAY' AND created_at >= ?`,
		startOfDay,
	).Scan(&bets, &pnl)
	return bets, pnl, err
}

// UpdatePickResult settles a pick as WON, LOST, or VOID and computes its profit.
func (r *Repository) UpdatePickResult(ctx context.Context, pickID int64, result models.PickResult) error {
	var stake, odd float64
	err := r.db.QueryRowContext(ctx, `SELECT stake, odd FROM picks WHERE id = ?`, pickID).Scan(&stake, &odd)
	if err != nil {
		return err
	}

	var profit float64
	switch result {
	case models.ResultWon:
		profit = stake * (odd - 1.0)
	case models.ResultLost:
		profit = -stake
	case models.ResultVoid, models.ResultPending:
		profit = 0
	default:
		return fmt.Errorf("invalid pick result %q", result)
	}

	_, err = r.db.ExecContext(
		ctx,
		`UPDATE picks SET result = ?, profit = ? WHERE id = ?`,
		string(result), profit, pickID,
	)
	return err
}

// QueryPicks returns picks filtered by optional sport, market, and date range.
func (r *Repository) QueryPicks(ctx context.Context, sport models.Sport, market models.MarketCode, from, to time.Time) ([]PickRecord, error) {
	query := `SELECT id, COALESCE(scan_run_id, 0), match_id, match_label, sport, market, odd, stake, verdict, reasons_json, result, profit, created_at FROM picks WHERE 1=1`
	var args []any
	if sport != "" {
		query += ` AND sport = ?`
		args = append(args, string(sport))
	}
	if market != "" {
		query += ` AND market = ?`
		args = append(args, string(market))
	}
	if !from.IsZero() {
		query += ` AND created_at >= ?`
		args = append(args, from.UTC())
	}
	if !to.IsZero() {
		query += ` AND created_at <= ?`
		args = append(args, to.UTC())
	}
	query += ` ORDER BY created_at DESC`

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []PickRecord
	for rows.Next() {
		var p PickRecord
		var reasonsRaw string
		if err := rows.Scan(&p.ID, &p.ScanRunID, &p.MatchID, &p.MatchLabel, &p.Sport, &p.Market, &p.Odd, &p.Stake, &p.Verdict, &reasonsRaw, &p.Result, &p.Profit, &p.CreatedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(reasonsRaw), &p.Reasons)
		out = append(out, p)
	}
	return out, rows.Err()
}

// StandingRecord represents a team's league standing row.
type StandingRecord struct {
	LeagueID  int
	TeamName  string
	Sport     models.Sport
	Rank      int
	Points    int
	Played    int
	GoalDiff  int
	Form      string
	UpdatedAt time.Time
}

// UpsertStanding stores or updates a team's standing in SQLite.
func (r *Repository) UpsertStanding(ctx context.Context, s StandingRecord) error {
	ts := s.UpdatedAt
	if ts.IsZero() {
		ts = time.Now().UTC()
	}
	_, err := r.db.ExecContext(
		ctx,
		`INSERT INTO league_standings (league_id, team_name, sport, rank, points, played, goal_diff, form, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(league_id, team_name, sport) DO UPDATE SET
		   rank = excluded.rank, points = excluded.points, played = excluded.played,
		   goal_diff = excluded.goal_diff, form = excluded.form, updated_at = excluded.updated_at`,
		s.LeagueID, strings.ToLower(strings.TrimSpace(s.TeamName)), string(s.Sport),
		s.Rank, s.Points, s.Played, s.GoalDiff, s.Form, ts.UTC(),
	)
	return err
}

// GetStanding retrieves a team's most recent league standing.
func (r *Repository) GetStanding(ctx context.Context, teamName string, sport models.Sport) (StandingRecord, bool, error) {
	var s StandingRecord
	err := r.db.QueryRowContext(
		ctx,
		`SELECT league_id, team_name, sport, rank, points, played, goal_diff, form, updated_at
		 FROM league_standings WHERE team_name = ? AND sport = ? ORDER BY updated_at DESC LIMIT 1`,
		strings.ToLower(strings.TrimSpace(teamName)), string(sport),
	).Scan(&s.LeagueID, &s.TeamName, &s.Sport, &s.Rank, &s.Points, &s.Played, &s.GoalDiff, &s.Form, &s.UpdatedAt)
	if err == sql.ErrNoRows {
		return StandingRecord{}, false, nil
	}
	return s, err == nil, err
}

// RecordSyncRun records a completed 72-hour team/standings sync.
func (r *Repository) RecordSyncRun(ctx context.Context, sport models.Sport, leagues []int, teamsSynced int) error {
	raw, _ := json.Marshal(leagues)
	_, err := r.db.ExecContext(
		ctx,
		`INSERT INTO sync_runs (sport, leagues_json, teams_synced, synced_at) VALUES (?, ?, ?, ?)`,
		string(sport), string(raw), teamsSynced, time.Now().UTC(),
	)
	return err
}

// GetLastSyncRun returns the timestamp and team count of the most recent sync for a sport.
func (r *Repository) GetLastSyncRun(ctx context.Context, sport models.Sport) (time.Time, int, bool, error) {
	var ts time.Time
	var count int
	err := r.db.QueryRowContext(
		ctx,
		`SELECT synced_at, teams_synced FROM sync_runs WHERE sport = ? ORDER BY synced_at DESC LIMIT 1`,
		string(sport),
	).Scan(&ts, &count)
	if err == sql.ErrNoRows {
		return time.Time{}, 0, false, nil
	}
	return ts, count, err == nil, err
}
