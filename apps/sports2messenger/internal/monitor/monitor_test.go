package monitor

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/nikoksr/notify"

	"github.com/toozej/monogo/apps/sports2messenger/internal/config"
	"github.com/toozej/monogo/apps/sports2messenger/internal/sports"
)

const nhl = "hockey/nhl"
const nba = "basketball/nba"

type sourceStub struct {
	games     map[string][]sports.Game
	errs      map[string]error
	calls     []string
	goals     []sports.Goal
	goalErr   error
	goalCalls int
}

func (s *sourceStub) Games(_ context.Context, league string, from, through time.Time) ([]sports.Game, error) {
	s.calls = append(s.calls, league)
	if through.Sub(from) < 3*24*time.Hour {
		return nil, errors.New("query window missed a local day")
	}
	return s.games[league], s.errs[league]
}

func (s *sourceStub) Goals(_ context.Context, _ sports.Game) ([]sports.Goal, error) {
	s.goalCalls++
	return s.goals, s.goalErr
}

type receiver struct {
	subjects, bodies []string
	err              error
}

func (r *receiver) Send(_ context.Context, subject, body string) error {
	if r.err != nil {
		return r.err
	}
	r.subjects = append(r.subjects, subject)
	r.bodies = append(r.bodies, body)
	return nil
}

func TestLiveSubscriptionsAndRestart(t *testing.T) {
	now := time.Date(2026, 11, 28, 19, 0, 0, 0, time.UTC)
	game := sports.Game{
		ID: "42", League: nhl, Start: now.Add(time.Minute),
		Away: sports.Team{ID: "1", Name: "Seattle Kraken", Abbreviation: "SEA"},
		Home: sports.Team{ID: "2", Name: "Boston Bruins", Abbreviation: "BOS"},
	}
	source := &sourceStub{games: map[string][]sports.Game{nhl: {game}}}
	users := []config.User{
		{ID: "casey", Endpoints: []string{"one", "two", "two"}, Location: time.UTC,
			Live: []config.Subscription{
				{League: nhl, Teams: []string{"sea"}, Games: []string{"99"}, Events: []string{config.Start, config.Goal, config.ScoreChange}},
				{League: nhl, Games: []string{"42"}, Events: []string{config.Start, config.PeriodEnd, config.Final}},
			}},
		{ID: "alex", Endpoints: []string{"league"}, Location: time.UTC,
			Live: []config.Subscription{{League: nhl, Events: []string{config.Final}}}},
		{ID: "no-match", Endpoints: []string{"unused"}, Location: time.UTC,
			Live: []config.Subscription{{League: nhl, Teams: []string{"NYR"}, Events: []string{config.Final}}}},
	}
	one, two, league, unused := new(receiver), new(receiver), new(receiver), new(receiver)
	senders := map[string]notify.Notifier{"one": one, "two": two, "league": league, "unused": unused}
	path := filepath.Join(t.TempDir(), "state.json")
	m, err := New(source, users, senders, path)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Poll(t.Context(), now); err != nil {
		t.Fatal(err)
	}
	game.Live, game.HasScore = true, true
	source.games[nhl] = []sports.Game{game}
	two.err = errors.New("destination unavailable")
	if err := m.Poll(t.Context(), now.Add(time.Minute)); err == nil {
		t.Fatal("expected failed delivery")
	}
	if !reflect.DeepEqual(one.subjects, []string{"Game started"}) || len(two.subjects) != 0 {
		t.Fatalf("start sends = %v, %v", one.subjects, two.subjects)
	}

	m, err = New(source, users, senders, path)
	if err != nil {
		t.Fatal(err)
	}
	two.err = nil
	game.Score = sports.Score{Away: 1, Home: 1}
	game.EndedPeriods = 1
	game.PeriodScores = map[int]sports.Score{1: game.Score}
	source.games[nhl] = []sports.Game{game}
	source.goals = []sports.Goal{
		{Score: sports.Score{Away: 1}, Team: "Seattle Kraken", Clock: "15:00"},
		{Score: game.Score, Team: "Boston Bruins"},
	}
	if err := m.Poll(t.Context(), now.Add(3*time.Minute)); err != nil {
		t.Fatal(err)
	}
	game.Live, game.Final, game.EndedPeriods = false, true, 2
	source.games[nhl] = []sports.Game{game}
	for range 2 {
		if err := m.Poll(t.Context(), now.Add(5*time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	want := []string{"Game started", "Goal for Seattle Kraken (15:00)", "Goal for Boston Bruins", "Period 1 ended", "Period 2 ended", "Final score"}
	if !slices.Equal(one.subjects, want) || !slices.Equal(two.subjects, want) ||
		!slices.Equal(league.subjects, []string{"Final score"}) || len(unused.subjects) != 0 {
		t.Fatalf("routed alerts = %v / %v / %v / %v", one.subjects, two.subjects, league.subjects, unused.subjects)
	}
	if source.goalCalls != 1 || !slices.Equal(source.calls, []string{nhl, nhl, nhl, nhl, nhl}) ||
		!strings.Contains(two.bodies[3], "1–1") {
		t.Fatalf("score or poll counts mismatch: %v, %d, %v", two.bodies, source.goalCalls, source.calls)
	}
}

func TestDigestTimezoneAndProviderRetry(t *testing.T) {
	zone := time.FixedZone("Pacific", -8*3600)
	now := time.Date(2026, 11, 28, 8, 0, 0, 0, zone)
	game := sports.Game{ID: "42", League: nhl, Start: now.Add(-10 * time.Hour), Status: "Final",
		HasScore: true, Final: true, Score: sports.Score{Away: 3},
		Away: sports.Team{Name: "Seattle"}, Home: sports.Team{Name: "Boston"}}
	scheduled := game
	scheduled.ID = "43"
	scheduled.Start = game.Start.Add(time.Hour)
	scheduled.Status, scheduled.HasScore, scheduled.Final = "Postponed", false, false
	source := &sourceStub{games: map[string][]sports.Game{nhl: {scheduled, game}}, errs: map[string]error{nba: errors.New("unavailable")}}
	r := new(receiver)
	m, err := New(source, []config.User{{
		ID: "digest", Endpoints: []string{"viewer"}, Location: zone, DigestMinute: 480, DigestLeagues: []string{nhl, nba, nhl},
	}}, map[string]notify.Notifier{"viewer": r}, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Poll(t.Context(), now); err == nil || len(r.subjects) != 0 {
		t.Fatalf("partial digest escaped: %v, %v", err, r.subjects)
	}
	delete(source.errs, nba)
	for range 2 {
		if err := m.Poll(t.Context(), now.Add(time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	if !slices.Equal(r.subjects, []string{"Scores for 2026-11-27"}) ||
		!slices.Equal(r.bodies, []string{"hockey/nhl\nSeattle 3–0 Boston (Final)\nSeattle at Boston (Postponed)"}) {
		t.Fatalf("digest = %v, %v", r.subjects, r.bodies)
	}
}

func TestMissingGoalFeedAndCorrections(t *testing.T) {
	game := sports.Game{ID: "1", League: nhl, Live: true, HasScore: true,
		Away: sports.Team{Name: "Seattle", ID: "1"}, Home: sports.Team{Name: "Boston"}}
	source := &sourceStub{games: map[string][]sports.Game{nhl: {game}}, goalErr: errors.New("missing play by play")}
	r := new(receiver)
	m, err := New(source, []config.User{{ID: "live", Location: time.UTC, Endpoints: []string{"r"},
		Live: []config.Subscription{{League: nhl, Teams: []string{"1"}, Events: []string{config.Goal, config.ScoreChange}}}}},
		map[string]notify.Notifier{"r": r}, "")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err := m.Poll(t.Context(), now); err != nil {
		t.Fatal(err)
	}
	game.Score.Away = 2
	source.games[nhl] = []sports.Game{game}
	if err := m.Poll(t.Context(), now); err == nil {
		t.Fatal("expected goal feed error")
	}
	game.Score.Away = 1
	source.games[nhl] = []sports.Game{game}
	if err := m.Poll(t.Context(), now); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(r.subjects, []string{"Score update", "Score update"}) ||
		!slices.Equal(r.bodies, []string{"Seattle 2–0 Boston", "Seattle 1–0 Boston"}) || source.goalCalls != 1 {
		t.Fatalf("updates = %v, %v", r.subjects, r.bodies)
	}
}

func TestStateErrorsAndExpiry(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "invalid.json")
	for _, body := range []string{"{bad", "{}"} {
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := New(nil, nil, nil, path); err == nil {
			t.Fatal("invalid state loaded")
		}
	}
	m, err := New(nil, nil, nil, filepath.Join(dir, "missing", "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	m.state.Games["stale"] = snapshot{Seen: now.Add(-96 * time.Hour)}
	m.state.Pending = []message{{Created: now.Add(-49 * time.Hour)}, {Created: now, User: "removed"}}
	if err := m.Poll(t.Context(), now); err == nil || len(m.state.Pending) != 0 || len(m.state.Games) != 0 {
		t.Fatalf("save error or expiry not handled: %v, %+v", err, m.state)
	}
}

func TestChunksPreserveUTF8(t *testing.T) {
	body := strings.Repeat("A team and another team\n", 40) + strings.Repeat("世", 400)
	parts := chunks(body)
	for _, part := range parts {
		if len(part) > 800 || !utf8.ValidString(part) {
			t.Fatalf("invalid part of %d bytes", len(part))
		}
	}
	if strings.ReplaceAll(strings.Join(parts, ""), "\n", "") != strings.ReplaceAll(body, "\n", "") {
		t.Fatal("chunking lost content")
	}
}
