package sports

import (
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

const hockeyScoreboard = `{"events":[
 {"id":"42","date":"2026-04-11T16:30Z","competitions":[{
   "competitors":[
     {"homeAway":"home","score":"1","team":{"id":"1","displayName":"Boston Bruins","abbreviation":"BOS"},
      "linescores":[{"period":1,"value":0.0},{"period":2,"value":1.0}]},
     {"homeAway":"away","score":"2","team":{"id":"20","displayName":"Tampa Bay Lightning","abbreviation":"TB"},
      "linescores":[{"period":1,"value":1.0},{"period":2,"value":1.0}]}],
   "status":{"period":2,"type":{"name":"STATUS_INTERMISSION","state":"in","shortDetail":"End of 2nd"}}
 }]},
 {"id":"ignored","date":"bad"}
]}`

func TestHockeyScoreboardAndGoals(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/hockey/nhl/scoreboard":
			if got := r.URL.Query().Get("dates"); got != "20260411" {
				if got != "20260410" && got != "20260412" {
					t.Errorf("dates = %s", got)
				}
				_, _ = io.WriteString(w, `{"events":[]}`)
				return
			}
			_, _ = io.WriteString(w, hockeyScoreboard)
		case "/hockey/nhl/summary":
			if got := r.URL.Query().Get("event"); got != "42" {
				t.Errorf("event = %s", got)
			}
			_, _ = io.WriteString(w, `{"plays":[
 {"scoringPlay":true,"sequenceNumber":"8","type":{"id":"505"},"team":{"id":"1"},"awayScore":2,"homeScore":1},
 {"scoringPlay":true,"sequenceNumber":"5","type":{"id":"505"},"team":{"id":"20"},"awayScore":1,"homeScore":0,"clock":{"displayValue":"9:48"}},
 {"scoringPlay":false,"sequenceNumber":"9"},
 {"scoringPlay":true,"sequenceNumber":"10","type":{"id":"505"},"team":{"id":"other"}}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	source := ESPN{BaseURL: server.URL + "/", Client: server.Client()}
	from := time.Date(2026, 4, 10, 2, 0, 0, 0, time.UTC)
	games, err := source.Games(t.Context(), "hockey/nhl", from, from.AddDate(0, 0, 2))
	if err != nil || len(games) != 1 {
		t.Fatalf("games = %+v, error = %v", games, err)
	}
	game := games[0]
	if !game.Live || !game.HasScore || game.Final || game.EndedPeriods != 2 ||
		game.PeriodScores[1] != (Score{Away: 1}) || game.PeriodScores[2] != game.Score ||
		game.Result(game.Score) != "Tampa Bay Lightning 2–1 Boston Bruins" {
		t.Fatalf("unexpected game: %+v", game)
	}
	goals, err := source.Goals(t.Context(), game)
	want := []Goal{{Score: Score{Away: 1}, Team: "Tampa Bay Lightning", Clock: "9:48"}, {Score: game.Score, Team: "Boston Bruins"}}
	if err != nil || !reflect.DeepEqual(goals, want) {
		t.Fatalf("goals = %+v, error = %v", goals, err)
	}
}

func TestSoccerGoalsAndHalftime(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"events":[{"id":"99","date":"2026-04-11T16:30:00Z","competitions":[{
 "competitors":[{"homeAway":"away","score":"1","team":{"id":"2","displayName":"Away"}},
 {"homeAway":"home","score":"1","team":{"id":"1","displayName":"Home"}}],
 "status":{"period":2,"type":{"name":"STATUS_HALFTIME","state":"in","shortDetail":"HT"}},
 "details":[
 {"team":{"id":"1"},"clock":{"displayValue":"5'"},"scoringPlay":true},
 {"team":{"id":"1"},"scoringPlay":true,"shootout":true},
 {"team":{"id":"2"},"scoringPlay":true},
 {"team":{"id":"3"},"scoringPlay":true},
 {"team":{"id":"2"},"scoringPlay":false}
 ]}]}]}`)
	}))
	defer server.Close()
	source := ESPN{BaseURL: server.URL, Client: server.Client()}
	games, err := source.Games(t.Context(), "soccer/eng.1", time.Now(), time.Now())
	if err != nil || len(games) != 1 || games[0].EndedPeriods != 1 || games[0].PeriodScores[1] != (Score{Away: 1, Home: 1}) {
		t.Fatalf("games = %+v, error = %v", games, err)
	}
	goals, err := source.Goals(t.Context(), games[0])
	if err != nil || len(goals) != 2 || goals[0].Score != (Score{Home: 1}) || goals[1].Score != games[0].Score {
		t.Fatalf("goals = %+v, error = %v", goals, err)
	}
}

func TestScoreboardErrors(t *testing.T) {
	for _, tc := range []struct {
		name, response, want string
		code                 int
	}{
		{"rate limit", "", "HTTP 429", http.StatusTooManyRequests},
		{"invalid JSON", "{", "decode ESPN", http.StatusOK},
		{"missing result", "{}", "no events field", http.StatusOK},
		{"known empty", `{"events":[]}`, "", http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.code)
				_, _ = io.WriteString(w, tc.response)
			}))
			defer server.Close()
			source := ESPN{BaseURL: server.URL, Client: server.Client()}
			_, err := source.Games(t.Context(), "hockey/nhl", time.Now(), time.Now())
			if tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
				t.Fatalf("error = %v, want %q", err, tc.want)
			}
			if tc.code != http.StatusOK {
				if _, err := source.Goals(t.Context(), Game{League: "hockey/nhl"}); err == nil {
					t.Fatal("expected error from summary")
				}
			}
		})
	}
}

func TestEPLAndCollegeFootballRequests(t *testing.T) {
	for _, tc := range []struct {
		league, resource, group string
	}{
		{"soccer/eng.1", "soccer/eng.1", ""},
		{"football/college-football", "football/college-football", "80"},
		{"football/college-football-fcs", "football/college-football", "81"},
	} {
		t.Run(tc.league, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/"+tc.resource+"/scoreboard" || r.URL.Query().Get("groups") != tc.group {
					t.Errorf("scoreboard request = %s", r.URL)
				}
				_, _ = io.WriteString(w, hockeyScoreboard)
			}))
			defer server.Close()
			source := ESPN{BaseURL: server.URL, Client: server.Client()}
			date := time.Date(2026, 4, 11, 0, 0, 0, 0, time.UTC)
			games, err := source.Games(t.Context(), tc.league, date, date)
			if err != nil || len(games) != 1 || games[0].League != tc.league {
				t.Fatalf("games = %+v, error = %v", games, err)
			}
		})
	}
}

func TestCompletedPeriods(t *testing.T) {
	var s status
	if got := s.endedPeriods("hockey/nhl", false); got != 0 {
		t.Fatalf("scheduled periods = %d", got)
	}
	s.Period = 4
	s.Type.State = "in"
	if got := s.endedPeriods("hockey/nhl", false); got != 3 {
		t.Fatalf("in-progress periods = %d", got)
	}
	s.Type.State = "post"
	if got := s.endedPeriods("hockey/nhl", true); got != 4 {
		t.Fatalf("final periods = %d", got)
	}
	s.Type.State, s.Type.Name, s.Period = "in", "STATUS_HALFTIME", 2
	for league, want := range map[string]int{"basketball/nba": 2, "basketball/mens-college-basketball": 1, "football/nfl": 2} {
		if got := s.endedPeriods(league, false); got != want {
			t.Errorf("%s halftime periods = %d, want %d", league, got, want)
		}
	}
}

func TestCacheOnlyCompletedPastDates(t *testing.T) {
	counts := make(chan string, 8)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		date := r.URL.Query().Get("dates")
		counts <- date
		if date == "20260411" {
			_, _ = io.WriteString(w, hockeyScoreboard)
			return
		}
		_, _ = io.WriteString(w, `{"events":[]}`)
	}))
	defer server.Close()
	source := ESPN{BaseURL: server.URL, Client: server.Client()}
	from := time.Date(2026, 4, 10, 2, 0, 0, 0, time.UTC)
	through := from.AddDate(0, 0, 2)
	for range 2 {
		games, err := source.Games(t.Context(), "hockey/nhl", from, through)
		if err != nil || len(games) != 1 {
			t.Fatalf("games = %+v, error = %v", games, err)
		}
	}
	close(counts)
	hits := make(map[string]int)
	for date := range counts {
		hits[date]++
	}
	if hits["20260410"] != 1 || hits["20260411"] != 2 || hits["20260412"] != 2 {
		t.Fatalf("requests by date = %v", hits)
	}
}
