package monitor

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/nikoksr/notify"

	"github.com/toozej/monogo/apps/sports2messenger/internal/config"
)

func TestStartupSummary(t *testing.T) {
	user := config.User{
		ID: "Alex", Timezone: "America/Los_Angeles", DigestTime: "07:00",
		DigestLeagues: []string{nba, "soccer/usa.nwsl", nba},
		Live: []config.Subscription{
			{League: nhl, Teams: []string{"Seattle Kraken"}, Games: []string{"456"}, Events: []string{config.Start, config.Goal}},
			{League: "soccer/eng.1", Teams: []string{"360", "393"}, Events: []string{config.Goal, config.Final}},
			{League: "soccer/custom", Events: []string{config.Final}},
		},
	}
	got := startupSummary(user)
	want := "Hey Alex! Here's what I'm watching for you.\n" +
		"Live: NHL (1 game, Seattle Kraken), Premier League (2 teams), soccer/custom (all games).\n" +
		"Alerts: starts, goals, finals.\n" +
		"Daily scores: NBA, NWSL at 07:00 (America/Los_Angeles)."
	if got != want {
		t.Fatalf("startup summary = %q, want %q", got, want)
	}

	user.ID = strings.Repeat("⚽", 100)
	user.DigestLeagues = []string{"soccer/g.1", "soccer/f.1", "soccer/e.1", "soccer/d.1", "soccer/c.1", "soccer/b.1", "soccer/a.1"}
	got = startupSummary(user)
	if !utf8.ValidString(got) || !strings.Contains(got, "…!") || !strings.Contains(got, "+2 more") || len(chunks(got)) != 1 {
		t.Fatalf("startup summary did not fit in a single message: %q", got)
	}
}

type failingStartupReceiver struct {
	receiver
	attempts int
}

func (r *failingStartupReceiver) Send(ctx context.Context, subject, body string) error {
	r.attempts++
	return r.receiver.Send(ctx, subject, body)
}

func TestStartupRetriesAndKeepsExistingAlerts(t *testing.T) {
	user := config.User{
		ID: "alex", Location: time.UTC, Endpoints: []string{"ok", "ok", "failed"},
		Live: []config.Subscription{{League: nhl, Events: []string{config.Final}}},
	}
	otherUser := config.User{
		ID: "sam", Location: time.UTC, Endpoints: []string{"separate"},
		Live: []config.Subscription{{League: nba, Events: []string{config.Final}}},
	}
	ok, separate := new(receiver), new(receiver)
	failed := &failingStartupReceiver{receiver: receiver{err: errors.New("network down")}}
	source := &sourceStub{}
	senders := map[string]notify.Notifier{"ok": ok, "failed": failed, "separate": separate}
	path := filepath.Join(t.TempDir(), "state.json")
	m, err := New(source, []config.User{user, otherUser}, senders, path)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	m.state.Pending = []message{
		{User: user.ID, Endpoint: "ok", Subject: "Old greeting", Created: now.Add(-time.Minute), Startup: true},
		{User: user.ID, Endpoint: "failed", Subject: "Old greeting", Created: now.Add(-time.Minute), Startup: true},
		{User: user.ID, Endpoint: "ok", Subject: "Queued score", Created: now.Add(-time.Minute)},
		{User: user.ID, Endpoint: "failed", Subject: "Queued score", Created: now.Add(-time.Minute)},
	}
	const greeting = "sports2messenger v1.2.3 is on!"
	if err := m.Start(t.Context(), now, "v1.2.3"); err == nil || !strings.Contains(err.Error(), "network down") {
		t.Fatalf("startup error = %v", err)
	}
	if !slices.Equal(ok.subjects, []string{greeting, "Queued score"}) ||
		!slices.Equal(separate.subjects, []string{greeting}) ||
		!strings.Contains(separate.bodies[0], "Hey sam!") ||
		failed.attempts != 1 || !slices.Equal(source.calls, []string{nba, nhl}) {
		t.Fatalf("startup sends = %v, %v, failed attempts = %d, polls = %v", ok.subjects, separate.subjects, failed.attempts, source.calls)
	}
	s, err := loadState(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Pending) != 2 || s.Pending[0].Subject != "Queued score" || s.Pending[1].Subject != greeting {
		t.Fatalf("pending messages = %+v", s.Pending)
	}
	failed.err = nil
	if err := m.Poll(t.Context(), now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(failed.subjects, []string{"Queued score", greeting}) || len(ok.subjects) != 2 || len(separate.subjects) != 1 {
		t.Fatalf("unexpected retry sends: %v, %v, %v", ok.subjects, separate.subjects, failed.subjects)
	}
}
