package monitor

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/toozej/monogo/apps/sports2messenger/internal/config"
)

// Start announces the current configuration and runs the first score poll.
func (m *Monitor) Start(ctx context.Context, now time.Time, buildVersion string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	// Replace undelivered greetings from earlier runs with the current summary.
	m.state.Pending = slices.DeleteFunc(m.state.Pending, func(msg message) bool { return msg.Startup })
	for _, user := range m.users {
		m.enqueue(now, user, message{
			Subject: "sports2messenger " + buildVersion + " is on!",
			Body:    startupSummary(user),
			Startup: true,
		})
	}
	if err := m.state.save(m.path); err != nil {
		return fmt.Errorf("save startup alerts: %w", err)
	}
	failed := make(map[string]bool)
	sendErr := m.deliver(ctx, failed, true)
	return errors.Join(sendErr, m.poll(ctx, now, failed))
}

func startupSummary(user config.User) string {
	lines := []string{"Hey " + shortText(user.ID, 60) + "! Here's what I'm watching for you."}
	var live []string
	events := make(map[string]bool)
	for _, rule := range user.Live {
		live = append(live, liveDescription(rule))
		for _, event := range rule.Events {
			events[event] = true
		}
	}
	if len(live) > 0 {
		lines = append(lines, shortText("Live: "+shortList(live), 380)+".")
		var labels []string
		for _, option := range []struct{ event, label string }{
			{config.Start, "starts"}, {config.PeriodEnd, "period ends"},
			{config.Goal, "goals"}, {config.ScoreChange, "score changes"}, {config.Final, "finals"},
		} {
			if events[option.event] {
				labels = append(labels, option.label)
			}
		}
		if len(labels) > 0 {
			lines = append(lines, "Alerts: "+strings.Join(labels, ", ")+".")
		}
	}
	if len(user.DigestLeagues) > 0 {
		names := make([]string, 0, len(user.DigestLeagues))
		for _, league := range user.DigestLeagues {
			names = append(names, friendlyLeague(league))
		}
		lines = append(lines, shortText("Daily scores: "+shortList(names), 155)+
			" at "+user.DigestTime+" ("+shortText(user.Timezone, 50)+").")
	}
	return strings.Join(lines, "\n")
}

func liveDescription(rule config.Subscription) string {
	var filters []string
	var ids int
	for _, team := range rule.Teams {
		if _, err := strconv.ParseUint(team, 10, 64); err == nil {
			ids++
		} else {
			filters = append(filters, shortText(team, 45))
		}
	}
	if ids > 0 {
		filters = append(filters, selectionCount(ids, "team"))
	}
	if len(rule.Games) > 0 {
		filters = append(filters, selectionCount(len(rule.Games), "game"))
	}
	if len(filters) == 0 {
		return friendlyLeague(rule.League) + " (all games)"
	}
	return friendlyLeague(rule.League) + " (" + shortList(filters) + ")"
}

func selectionCount(n int, label string) string {
	if n != 1 {
		label += "s"
	}
	return fmt.Sprintf("%d %s", n, label)
}

func shortList(items []string) string {
	items = slices.Compact(slices.Sorted(slices.Values(items)))
	const maxItems = 5
	if len(items) <= maxItems {
		return strings.Join(items, ", ")
	}
	return fmt.Sprintf("%s, +%d more", strings.Join(items[:maxItems], ", "), len(items)-maxItems)
}

func shortText(value string, limit int) string {
	value = strings.Join(strings.Fields(value), " ")
	if len(value) <= limit {
		return value
	}
	end := limit - len("…")
	for !utf8.RuneStart(value[end]) {
		end--
	}
	return strings.TrimSpace(value[:end]) + "…"
}

var leagueNames = map[string]string{
	"baseball/mlb":                  "MLB",
	"basketball/nba":                "NBA",
	"basketball/wnba":               "WNBA",
	"football/nfl":                  "NFL",
	"football/college-football":     "NCAA FBS",
	"football/college-football-fcs": "NCAA FCS",
	"hockey/nhl":                    "NHL",
	"soccer/eng.1":                  "Premier League",
	"soccer/eng.2":                  "EFL Championship",
	"soccer/esp.1":                  "La Liga",
	"soccer/fra.1":                  "Ligue 1",
	"soccer/ger.1":                  "Bundesliga",
	"soccer/ita.1":                  "Serie A",
	"soccer/uefa.champions":         "Champions League",
	"soccer/usa.1":                  "MLS",
	"soccer/usa.nwsl":               "NWSL",
}

func friendlyLeague(league string) string {
	if name, ok := leagueNames[league]; ok {
		return name
	}
	return shortText(league, 45)
}
