package monitor

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/toozej/monogo/apps/sports2messenger/internal/config"
	"github.com/toozej/monogo/apps/sports2messenger/internal/sports"
)

type alert struct {
	event, subject, body string
}

func eventOrder(event string) int {
	switch event {
	case config.Start:
		return 0
	case config.PeriodEnd:
		return 2
	case config.Final:
		return 3
	default:
		return 1
	}
}

func changes(old snapshot, game sports.Game) []alert {
	var alerts []alert
	if !old.Started && game.Live {
		alerts = append(alerts, alert{config.Start, "Game started", game.Matchup()})
	}
	if game.HasScore && game.Score != old.Game.Score {
		alerts = append(alerts, alert{config.ScoreChange, "Score update", game.Result(game.Score)})
	}
	for period := old.Game.EndedPeriods + 1; period <= game.EndedPeriods; period++ {
		body := game.Matchup()
		if score, ok := game.PeriodScores[period]; ok {
			body = game.Result(score)
		} else if game.HasScore && game.Final && period == game.EndedPeriods {
			body = game.Result(game.Score)
		}
		alerts = append(alerts, alert{config.PeriodEnd, fmt.Sprintf("Period %d ended", period), body})
	}
	if game.Final {
		body := game.Matchup()
		if game.HasScore {
			body = game.Result(game.Score)
		}
		alerts = append(alerts, alert{config.Final, "Final score", body})
	}
	return alerts
}

func scoreIncreased(old snapshot, game sports.Game) bool {
	return game.HasScore && (game.Score.Away > old.Game.Score.Away || game.Score.Home > old.Game.Score.Home)
}

func goalChanges(previous sports.Score, game sports.Game, goals []sports.Goal) []alert {
	var alerts []alert
	current := previous
	for _, goal := range goals {
		score := goal.Score
		if score.Away <= current.Away && score.Home <= current.Home {
			continue
		}
		if score.Away < current.Away || score.Home < current.Home || score.Away > game.Score.Away ||
			score.Home > game.Score.Home || score.Away-current.Away+score.Home-current.Home != 1 {
			break
		}
		subject := "Goal for " + goal.Team
		if goal.Clock != "" {
			subject += " (" + goal.Clock + ")"
		}
		alerts = append(alerts, alert{config.Goal, subject, game.Result(score)})
		current = score
	}
	if current != game.Score {
		alerts = append(alerts, alert{config.Goal, "Score update", game.Result(game.Score)})
	}
	return alerts
}

func (m *Monitor) digest(now time.Time, user config.User, scores map[string][]sports.Game) {
	local := now.In(user.Location)
	if len(user.DigestLeagues) == 0 || local.Hour()*60+local.Minute() < user.DigestMinute {
		return
	}
	date := local.AddDate(0, 0, -1).Format(time.DateOnly)
	if m.state.Digests[user.ID] >= date {
		return
	}
	var summaries []string
	for _, league := range slices.Compact(slices.Sorted(slices.Values(user.DigestLeagues))) {
		games, ok := scores[league]
		if !ok {
			return // Wait until all scoreboards in the digest are available.
		}
		var daily []sports.Game
		for _, game := range games {
			if game.Start.In(user.Location).Format(time.DateOnly) == date {
				daily = append(daily, game)
			}
		}
		slices.SortFunc(daily, func(a, b sports.Game) int {
			if compared := a.Start.Compare(b.Start); compared != 0 {
				return compared
			}
			return cmp.Compare(a.ID, b.ID)
		})
		if len(daily) == 0 {
			continue
		}
		var lines []string
		for _, game := range daily {
			result := game.Matchup()
			if game.HasScore {
				result = game.Result(game.Score)
			}
			lines = append(lines, fmt.Sprintf("%s (%s)", result, game.Status))
		}
		summaries = append(summaries, league+"\n"+strings.Join(lines, "\n"))
	}
	if len(summaries) > 0 {
		m.enqueue(now, user, message{Subject: "Scores for " + date, Body: strings.Join(summaries, "\n\n")})
	}
	m.state.Digests[user.ID] = date
}
