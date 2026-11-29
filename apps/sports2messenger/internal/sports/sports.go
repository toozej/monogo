// Package sports defines the game data used by the monitor.
package sports

import (
	"context"
	"fmt"
	"time"
)

// Source supplies one league scoreboard and, when available, individual goals.
type Source interface {
	Games(ctx context.Context, league string, from, through time.Time) ([]Game, error)
	Goals(ctx context.Context, game Game) ([]Goal, error)
}

type Team struct {
	ID           string
	Name         string `json:"displayName"`
	Abbreviation string
}

type Score struct {
	Away, Home int
}

type Goal struct {
	Score       Score
	Team, Clock string
}

type Game struct {
	ID, League   string
	Start        time.Time
	Away, Home   Team
	Score        Score
	HasScore     bool
	Status       string
	Live, Final  bool
	EndedPeriods int
	PeriodScores map[int]Score
	Goals        []Goal
}

func (g Game) Matchup() string {
	return g.Away.Name + " at " + g.Home.Name
}

// Result formats a score in away-home order.
func (g Game) Result(score Score) string {
	return fmt.Sprintf("%s %d–%d %s", g.Away.Name, score.Away, score.Home, g.Home.Name)
}
