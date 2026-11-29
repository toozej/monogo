package monitor

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/nikoksr/notify"

	"github.com/toozej/monogo/apps/sports2messenger/internal/config"
	"github.com/toozej/monogo/apps/sports2messenger/internal/sports"
)

type Monitor struct {
	source  sports.Source
	users   []config.User
	leagues []string
	senders map[string]notify.Notifier
	path    string
	state   state
}

func New(source sports.Source, users []config.User, senders map[string]notify.Notifier, path string) (*Monitor, error) {
	s, err := loadState(path)
	if err != nil {
		return nil, fmt.Errorf("load alert state: %w", err)
	}
	leagues := make(map[string]bool)
	for _, user := range users {
		for _, league := range user.DigestLeagues {
			leagues[league] = true
		}
		for _, live := range user.Live {
			leagues[live.League] = true
		}
	}
	return &Monitor{source: source, users: users, leagues: slices.Sorted(maps.Keys(leagues)), senders: senders, path: path, state: s}, nil
}

// Poll fetches scoreboards for each league before it attempts delivery.
func (m *Monitor) Poll(ctx context.Context, now time.Time) error {
	return m.poll(ctx, now, make(map[string]bool))
}

func (m *Monitor) poll(ctx context.Context, now time.Time, failed map[string]bool) error {
	scores := make(map[string][]sports.Game)
	var errs []error
	for _, league := range m.leagues {
		if err := ctx.Err(); err != nil {
			return err
		}
		games, err := m.source.Games(ctx, league, now.AddDate(0, 0, -2), now.AddDate(0, 0, 1))
		if err != nil {
			errs = append(errs, fmt.Errorf("fetch %s: %w", league, err))
		} else {
			scores[league] = games
		}
		for _, game := range games {
			if err := m.observe(ctx, now, game); err != nil {
				errs = append(errs, fmt.Errorf("fetch goals for %s game %s: %w", league, game.ID, err))
			}
		}
	}
	for _, user := range m.users {
		m.digest(now, user, scores)
	}
	m.prune(now)
	if err := m.state.save(m.path); err != nil {
		return errors.Join(errors.Join(errs...), fmt.Errorf("save alert state: %w", err))
	}
	return errors.Join(errors.Join(errs...), m.deliver(ctx, failed, false))
}

func (m *Monitor) observe(ctx context.Context, now time.Time, game sports.Game) error {
	key := game.League + "/" + game.ID
	old, seen := m.state.Games[key]
	// Preserve period progress if a feed briefly reports an earlier period.
	game.EndedPeriods = max(game.EndedPeriods, old.Game.EndedPeriods)
	started := old.Started || game.Live || game.Final || game.HasScore
	var goalErr error
	if seen && !old.Game.Final {
		events := changes(old, game)
		if scoreIncreased(old, game) && m.hasGoalSubscriber(game) {
			var goals []sports.Goal
			goals, goalErr = m.source.Goals(ctx, game)
			events = append(events, goalChanges(old.Game.Score, game, goals)...)
		}
		slices.SortStableFunc(events, func(a, b alert) int {
			return eventOrder(a.event) - eventOrder(b.event)
		})
		for _, user := range m.users {
			goalSent := wants(user, game, config.Goal) && scoreIncreased(old, game)
			for _, event := range events {
				if event.event == config.ScoreChange && goalSent {
					continue
				}
				if wants(user, game, event.event) {
					m.enqueue(now, user, message{Subject: event.subject, Body: event.body})
				}
			}
		}
	}
	// Keep a score baseline if a temporary feed response omits the scores.
	if !game.HasScore && old.Game.HasScore {
		game.Score = old.Game.Score
		game.HasScore = true
	}
	game.Final = game.Final || old.Game.Final
	game.Goals, game.PeriodScores = nil, nil
	m.state.Games[key] = snapshot{Game: game, Seen: now, Started: started}
	return goalErr
}

func (m *Monitor) hasGoalSubscriber(game sports.Game) bool {
	return slices.ContainsFunc(m.users, func(u config.User) bool { return wants(u, game, config.Goal) })
}

func wants(user config.User, game sports.Game, event string) bool {
	for _, sub := range user.Live {
		if sub.League != game.League || !slices.Contains(sub.Events, event) {
			continue
		}
		if len(sub.Teams)+len(sub.Games) == 0 || slices.Contains(sub.Games, game.ID) {
			return true
		}
		for _, filter := range sub.Teams {
			if teamMatches(filter, game.Away) || teamMatches(filter, game.Home) {
				return true
			}
		}
	}
	return false
}

func teamMatches(filter string, team sports.Team) bool {
	return filter == team.ID || strings.EqualFold(filter, team.Name) || strings.EqualFold(filter, team.Abbreviation)
}

func (m *Monitor) enqueue(now time.Time, user config.User, msg message) {
	msg.User = user.ID
	msg.Created = now
	// Leave room for titles and escaped text in services with short message limits.
	parts := chunks(msg.Body)
	for _, endpoint := range slices.Compact(slices.Sorted(slices.Values(user.Endpoints))) {
		msg.Endpoint = endpoint
		for _, part := range parts {
			msg.Body = part
			m.state.Pending = append(m.state.Pending, msg)
		}
	}
}

func chunks(body string) []string {
	const maxBytes = 800
	var result []string
	for len(body) > maxBytes {
		end := strings.LastIndexByte(body[:maxBytes], '\n')
		next := end + 1
		if end <= 0 {
			end = maxBytes
			for (body[end] & 0xc0) == 0x80 {
				end--
			}
			next = end
		}
		result = append(result, body[:end])
		body = body[next:]
	}
	return append(result, body)
}

func (m *Monitor) prune(now time.Time) {
	maps.DeleteFunc(m.state.Games, func(_ string, g snapshot) bool { return now.Sub(g.Seen) > 72*time.Hour })
	m.state.Pending = slices.DeleteFunc(m.state.Pending, func(msg message) bool {
		return now.Sub(msg.Created) >= 48*time.Hour || !slices.ContainsFunc(m.users, func(user config.User) bool {
			return user.ID == msg.User && slices.Contains(user.Endpoints, msg.Endpoint)
		})
	})
}

func (m *Monitor) deliver(ctx context.Context, failed map[string]bool, startupOnly bool) error {
	var errs []error
	for i := 0; i < len(m.state.Pending); {
		if err := ctx.Err(); err != nil {
			return errors.Join(errors.Join(errs...), err)
		}
		msg := m.state.Pending[i]
		if failed[msg.Endpoint] || (startupOnly && !msg.Startup) {
			i++
			continue
		}
		sender := m.senders[msg.Endpoint]
		sendCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		err := sender.Send(sendCtx, msg.Subject, msg.Body)
		cancel()
		if err != nil {
			failed[msg.Endpoint] = true
			errs = append(errs, fmt.Errorf("send to endpoint %q: %w", msg.Endpoint, err))
			i++
			continue
		}
		m.state.Pending = slices.Delete(m.state.Pending, i, i+1)
		if err := m.state.save(m.path); err != nil {
			return errors.Join(errors.Join(errs...), fmt.Errorf("save delivered alert: %w", err))
		}
	}
	return errors.Join(errs...)
}
