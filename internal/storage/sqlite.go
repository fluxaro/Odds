package storage

import (
	"database/sql"
	"fmt"

	_ "modernc.org/sqlite"
)

// OpenSQLite opens a SQLite database (file path or :memory:) and runs schema migrations.
func OpenSQLite(dsn string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite %s: %w", dsn, err)
	}
	if dsn == ":memory:" {
		db.SetMaxOpenConns(1)
	}
	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("ping sqlite: %w", err)
	}
	if err := migrate(db); err != nil {
		_ = db.Close()
		return nil, err
	}
	return db, nil
}

func migrate(db *sql.DB) error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS team_stats_cache (
			team TEXT NOT NULL,
			sport TEXT NOT NULL,
			payload_json TEXT NOT NULL,
			updated_at DATETIME NOT NULL,
			PRIMARY KEY (team, sport)
		);`,
		`CREATE TABLE IF NOT EXISTS scan_runs (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			timestamp DATETIME NOT NULL,
			sport TEXT NOT NULL,
			pick_limit INTEGER NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS picks (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			scan_run_id INTEGER,
			match_id TEXT NOT NULL,
			match_label TEXT NOT NULL,
			sport TEXT NOT NULL,
			market TEXT NOT NULL,
			odd REAL NOT NULL,
			stake REAL NOT NULL,
			verdict TEXT NOT NULL,
			reasons_json TEXT NOT NULL,
			result TEXT NOT NULL DEFAULT 'PENDING',
			profit REAL NOT NULL DEFAULT 0,
			created_at DATETIME NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS league_standings (
			league_id INTEGER NOT NULL,
			team_name TEXT NOT NULL,
			sport TEXT NOT NULL,
			rank INTEGER NOT NULL,
			points INTEGER NOT NULL,
			played INTEGER NOT NULL,
			goal_diff INTEGER NOT NULL,
			form TEXT NOT NULL,
			updated_at DATETIME NOT NULL,
			PRIMARY KEY (league_id, team_name, sport)
		);`,
		`CREATE TABLE IF NOT EXISTS sync_runs (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			sport TEXT NOT NULL,
			leagues_json TEXT NOT NULL,
			teams_synced INTEGER NOT NULL,
			synced_at DATETIME NOT NULL
		);`,
	}
	for _, stmt := range stmts {
		if _, err := db.Exec(stmt); err != nil {
			return fmt.Errorf("migrate sqlite: %w", err)
		}
	}
	return nil
}
