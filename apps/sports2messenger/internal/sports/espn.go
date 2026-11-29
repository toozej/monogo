package sports

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

const ESPNBaseURL = "https://site.api.espn.com/apis/site/v2/sports"

type ESPN struct {
	BaseURL string
	Client  *http.Client
	days    map[string]dayResult
}

type status struct {
	Period int
	Type   struct {
		Name, State, ShortDetail string
		Completed                bool
	}
}

type event struct {
	ID           string
	Date         string
	Competitions []struct {
		Competitors []competitor
		Status      status
		Details     []struct {
			Team                  struct{ ID string }
			Clock                 struct{ DisplayValue string }
			ScoringPlay, Shootout bool
		}
	}
}

type competitor struct {
	Team            Team
	HomeAway, Score string
	Linescores      []struct {
		Period int
		Value  float64
	}
}

type dayResult struct {
	games   []Game
	expires time.Time
}

func (e *ESPN) Games(ctx context.Context, league string, from, through time.Time) ([]Game, error) {
	first := from.UTC().Truncate(24 * time.Hour)
	last := through.UTC().Truncate(24 * time.Hour)
	today := last.AddDate(0, 0, -1).Format("20060102")
	now := time.Now()
	if e.days == nil {
		e.days = make(map[string]dayResult)
	}
	maps.DeleteFunc(e.days, func(_ string, day dayResult) bool { return !day.expires.After(now) })

	var games []Game
	var errs []error
	seen := make(map[string]bool)
	for day := first; !day.After(last); day = day.AddDate(0, 0, 1) {
		if err := ctx.Err(); err != nil {
			return games, errors.Join(errors.Join(errs...), err)
		}
		date := day.Format("20060102")
		key := league + "/" + date
		cached, ok := e.days[key]
		daily := cached.games
		if !ok {
			var err error
			daily, err = e.day(ctx, league, date)
			if err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", date, err))
				continue
			}
			if date < today && !slices.ContainsFunc(daily, func(g Game) bool { return !g.Final }) {
				e.days[key] = dayResult{games: daily, expires: now.Add(time.Hour)}
			}
		}
		for _, g := range daily {
			if !seen[g.ID] {
				games = append(games, g)
				seen[g.ID] = true
			}
		}
	}
	return games, errors.Join(errs...)
}

func (e *ESPN) day(ctx context.Context, league, date string) ([]Game, error) {
	query := url.Values{"dates": {date}, "limit": {"1000"}}
	resourceLeague := league
	// ESPN's default college scoreboards omit games outside their featured groups.
	switch league {
	case "football/college-football":
		query.Set("groups", "80")
	case "football/college-football-fcs":
		resourceLeague = "football/college-football"
		query.Set("groups", "81")
	case "basketball/mens-college-basketball", "basketball/womens-college-basketball":
		query.Set("groups", "50")
	}
	var data struct{ Events *[]event }
	if err := e.get(ctx, resourceLeague, "scoreboard", query, &data); err != nil {
		return nil, err
	}
	if data.Events == nil {
		return nil, errors.New("scoreboard has no events field")
	}
	games := make([]Game, 0, len(*data.Events))
	for _, event := range *data.Events {
		if game, ok := event.game(league); ok {
			games = append(games, game)
		}
	}
	return games, nil
}

func (e *ESPN) get(ctx context.Context, league, resource string, query url.Values, data any) error {
	address := strings.TrimRight(e.BaseURL, "/") + "/" + league + "/" + resource + "?" + query.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return err
	}
	resp, err := e.Client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("ESPN %s returned HTTP %d", resource, resp.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(data); err != nil {
		return fmt.Errorf("decode ESPN %s: %w", resource, err)
	}
	return nil
}

func (e event) game(league string) (Game, bool) {
	start, err := time.Parse(time.RFC3339, e.Date)
	if err != nil {
		start, err = time.Parse("2006-01-02T15:04Z07:00", e.Date)
	}
	if e.ID == "" || err != nil || len(e.Competitions) != 1 {
		return Game{}, false
	}
	comp := e.Competitions[0]
	if len(comp.Competitors) != 2 {
		return Game{}, false
	}
	away, home := comp.Competitors[0], comp.Competitors[1]
	if away.HomeAway == "home" {
		away, home = home, away
	}
	if away.HomeAway != "away" || home.HomeAway != "home" || away.Team.ID == "" || home.Team.ID == "" {
		return Game{}, false
	}
	g := Game{ID: e.ID, League: league, Start: start, Away: away.Team, Home: home.Team}
	g.Live = comp.Status.Type.State == "in"
	g.Final = comp.Status.Type.Completed
	g.Status = comp.Status.Type.ShortDetail
	if g.Status == "" {
		g.Status = "Scheduled"
	}
	as, aerr := strconv.Atoi(away.Score)
	hs, herr := strconv.Atoi(home.Score)
	g.Score = Score{Away: as, Home: hs}
	g.HasScore = aerr == nil && herr == nil && (g.Live || g.Final || comp.Status.Period > 0)
	g.EndedPeriods = comp.Status.endedPeriods(league, g.Final)
	g.PeriodScores = periodScores(away, home)
	if g.Live && g.HasScore && g.EndedPeriods > 0 && comp.Status.periodBreak() {
		g.PeriodScores[g.EndedPeriods] = g.Score
	}
	if strings.HasPrefix(league, "soccer/") {
		var score Score
		for _, play := range comp.Details {
			if !play.ScoringPlay || play.Shootout {
				continue
			}
			team := g.Home
			switch play.Team.ID {
			case g.Away.ID:
				score.Away++
				team = g.Away
			case g.Home.ID:
				score.Home++
			default:
				continue
			}
			g.Goals = append(g.Goals, Goal{Score: score, Team: team.Name, Clock: play.Clock.DisplayValue})
		}
	}
	return g, true
}

func (s status) endedPeriods(league string, final bool) int {
	if s.Period <= 0 || (s.Type.State != "in" && !final) {
		return 0
	}
	if s.Type.Name == "STATUS_HALFTIME" {
		switch {
		case league == "basketball/mens-college-basketball":
			return 1
		case strings.HasPrefix(league, "basketball/"), strings.HasPrefix(league, "football/"):
			return 2
		default:
			return 1
		}
	}
	if final || s.periodBreak() {
		return s.Period
	}
	return s.Period - 1
}

func (s status) periodBreak() bool {
	switch s.Type.Name {
	case "STATUS_HALFTIME", "STATUS_END_PERIOD", "STATUS_END_QUARTER", "STATUS_END_OF_PERIOD",
		"STATUS_END_OF_QUARTER", "STATUS_INTERMISSION", "STATUS_END_INNING", "STATUS_END_OF_INNING":
		return true
	default:
		return false
	}
}

func periodScores(away, home competitor) map[int]Score {
	result := make(map[int]Score)
	var a, h int
	for i := range min(len(away.Linescores), len(home.Linescores)) {
		period := i + 1
		left, right := away.Linescores[i], home.Linescores[i]
		if (left.Period != 0 && left.Period != period) || (right.Period != 0 && right.Period != period) {
			break
		}
		a += int(left.Value)
		h += int(right.Value)
		result[period] = Score{Away: a, Home: h}
	}
	return result
}

func (e *ESPN) Goals(ctx context.Context, g Game) ([]Goal, error) {
	if !strings.HasPrefix(g.League, "hockey/") {
		return g.Goals, nil
	}
	type play struct {
		Type                 struct{ ID string }
		Team                 struct{ ID string }
		Clock                struct{ DisplayValue string }
		SequenceNumber       string
		AwayScore, HomeScore int
		ScoringPlay          bool
	}
	var data struct{ Plays []play }
	if err := e.get(ctx, g.League, "summary", url.Values{"event": {g.ID}}, &data); err != nil {
		return nil, err
	}
	slices.SortStableFunc(data.Plays, func(a, b play) int {
		left, _ := strconv.Atoi(a.SequenceNumber)
		right, _ := strconv.Atoi(b.SequenceNumber)
		return left - right
	})
	var goals []Goal
	for _, play := range data.Plays {
		if !play.ScoringPlay || play.Type.ID != "505" {
			continue
		}
		team := g.Home
		if play.Team.ID == g.Away.ID {
			team = g.Away
		} else if play.Team.ID != g.Home.ID {
			continue
		}
		goals = append(goals, Goal{Score: Score{Away: play.AwayScore, Home: play.HomeScore}, Team: team.Name, Clock: play.Clock.DisplayValue})
	}
	return goals, nil
}
