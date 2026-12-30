package stats

import (
	"bet-scanner/internal/models"
	"path/filepath"
	"testing"
)

func TestTeamResolver(t *testing.T) {
	r, err := NewTeamResolver(filepath.Join("..", "..", "configs", "team_aliases.yaml"))
	if err != nil {
		t.Fatalf("NewTeamResolver: %v", err)
	}

	cases := []struct {
		sport models.Sport
		in    string
		want  string
	}{
		{models.SportFootball, "Man Utd FC", "Manchester United"},
		{models.SportFootball, "Atlético CF", "Atletico Madrid"},
		{models.SportFootball, "Olympique Lyonnais", "Lyon"},
		{models.SportBasketball, "LA Lakers", "Los Angeles Lakers"},
		{models.SportFootball, "Arsenal FC", "Arsenal"},
	}

	for _, tc := range cases {
		got := r.Resolve(tc.sport, tc.in)
		if got != tc.want {
			t.Errorf("Resolve(%s, %q) = %q, want %q", tc.sport, tc.in, got, tc.want)
		}
	}
}
