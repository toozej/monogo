// Package config loads and validates subscriptions and delivery endpoints.
package config

import (
	"fmt"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // Make IANA time zones available in scratch images.

	"gopkg.in/yaml.v3"

	"github.com/toozej/monogo/apps/sports2messenger/internal/sports"
	shared "github.com/toozej/monogo/pkg/config"
)

const (
	Start       = "start"
	PeriodEnd   = "period_end"
	Final       = "final"
	Goal        = "goal"
	ScoreChange = "score_change"
)

type Config struct {
	APIURL       string              `yaml:"api_url" env:"SPORTS2MESSENGER_API_URL"`
	StateDir     string              `yaml:"state_dir" env:"SPORTS2MESSENGER_STATE_DIR"`
	PollInterval string              `yaml:"poll_interval" env:"SPORTS2MESSENGER_POLL_INTERVAL"`
	Endpoints    map[string]Endpoint `yaml:"endpoints"`
	Users        []User              `yaml:"users"`

	EndpointOverride string        `yaml:"-" env:"SPORTS2MESSENGER_ENDPOINTS"`
	UserOverride     string        `yaml:"-" env:"SPORTS2MESSENGER_USERS"`
	Interval         time.Duration `yaml:"-"`
}

type Endpoint struct {
	Type      string `yaml:"type"`
	Recipient string `yaml:"recipient"`
	Token     string `yaml:"token"`
	TokenEnv  string `yaml:"token_env"`
}

type User struct {
	ID            string         `yaml:"id"`
	Endpoints     []string       `yaml:"endpoints"`
	Timezone      string         `yaml:"timezone"`
	DigestTime    string         `yaml:"digest_time"`
	DigestLeagues []string       `yaml:"digest_leagues"`
	Live          []Subscription `yaml:"live"`
	Location      *time.Location `yaml:"-"`
	DigestMinute  int            `yaml:"-"`
}

type Subscription struct {
	League string   `yaml:"league"`
	Teams  []string `yaml:"teams"`
	Games  []string `yaml:"games"`
	Events []string `yaml:"events"`
}

var leaguePath = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*/[a-z0-9][a-z0-9.-]*$`)

// Load applies defaults, YAML, environment variables and explicitly set flags.
func Load(flags map[string]string) (Config, error) {
	env, err := shared.Load[struct {
		Path string `env:"SPORTS2MESSENGER_CONFIG"`
	}]()
	if err != nil {
		return Config{}, err
	}
	path := env.Path
	if value, ok := flags["config"]; ok {
		path = value
	}
	c := Config{APIURL: sports.ESPNBaseURL, StateDir: ".sports2messenger", PollInterval: "1m"}
	opt := shared.WithYAMLFile("sports2messenger.yaml")
	if path != "" {
		opt = shared.WithRequiredYAMLFile(path)
	}
	if err := shared.LoadInto(&c, opt, shared.WithoutDotEnv()); err != nil {
		return Config{}, err
	}
	for flag, target := range map[string]*string{
		"api-url": &c.APIURL, "state-dir": &c.StateDir, "poll-interval": &c.PollInterval,
		"endpoints": &c.EndpointOverride, "users": &c.UserOverride,
	} {
		if value, ok := flags[flag]; ok {
			*target = value
		}
	}
	if err := replaceYAML(c.EndpointOverride, &c.Endpoints); err != nil {
		return Config{}, fmt.Errorf("invalid endpoints override")
	}
	if err := replaceYAML(c.UserOverride, &c.Users); err != nil {
		return Config{}, fmt.Errorf("invalid users override")
	}
	return c, nil
}

func replaceYAML[T any](source string, target *T) error {
	if source == "" {
		return nil
	}
	var result T
	if err := yaml.Unmarshal([]byte(source), &result); err != nil {
		return err
	}
	*target = result
	return nil
}

// Prepare checks configuration and resolves each user's schedule.
func (c *Config) Prepare() error {
	if !httpURL(c.APIURL) {
		return fmt.Errorf("api_url must be an HTTP or HTTPS URL without credentials, a query, or a fragment")
	}
	interval, err := time.ParseDuration(c.PollInterval)
	if err != nil || interval <= 0 {
		return fmt.Errorf("poll_interval must be a positive duration")
	}
	c.Interval = interval
	if c.StateDir == "" || len(c.Users) == 0 {
		return fmt.Errorf("set state_dir and configure at least one user")
	}
	users := make(map[string]bool)
	for i := range c.Users {
		u := &c.Users[i]
		if u.ID == "" || users[u.ID] {
			return fmt.Errorf("each user must have a unique, nonempty ID")
		}
		users[u.ID] = true
		if err := u.prepare(c.Endpoints); err != nil {
			return fmt.Errorf("user %q: %w", u.ID, err)
		}
	}
	return nil
}

func (u *User) prepare(endpoints map[string]Endpoint) error {
	if len(u.Endpoints) == 0 || len(u.DigestLeagues)+len(u.Live) == 0 {
		return fmt.Errorf("configure at least one endpoint and one subscription")
	}
	for _, id := range u.Endpoints {
		endpoint, ok := endpoints[id]
		if !ok || id == "" {
			return fmt.Errorf("endpoint %q does not exist", id)
		}
		if err := endpoint.validate(); err != nil {
			return fmt.Errorf("endpoint %q: %w", id, err)
		}
	}
	if u.Timezone == "" {
		u.Timezone = "UTC"
	}
	location, err := time.LoadLocation(u.Timezone)
	if err != nil {
		return err
	}
	u.Location = location
	if u.DigestTime == "" {
		u.DigestTime = "07:00"
	}
	clock, err := time.Parse("15:04", u.DigestTime)
	if err != nil || len(u.DigestTime) != 5 {
		return fmt.Errorf("digest_time must use HH:MM in 24-hour format")
	}
	u.DigestMinute = clock.Hour()*60 + clock.Minute()
	for _, league := range u.DigestLeagues {
		if !leaguePath.MatchString(league) {
			return fmt.Errorf("invalid league %q: use sport/league", league)
		}
	}
	for i := range u.Live {
		if err := u.Live[i].prepare(); err != nil {
			return err
		}
	}
	return nil
}

func (s *Subscription) prepare() error {
	if !leaguePath.MatchString(s.League) {
		return fmt.Errorf("invalid league %q: use sport/league", s.League)
	}
	if len(s.Events) == 0 {
		s.Events = []string{Start, PeriodEnd, Final}
	}
	for _, event := range s.Events {
		switch event {
		case Start, PeriodEnd, Final, ScoreChange:
		case Goal:
			if !strings.HasPrefix(s.League, "hockey/") && !strings.HasPrefix(s.League, "soccer/") {
				return fmt.Errorf("goal requires a hockey or soccer league")
			}
		default:
			return fmt.Errorf("unknown live event %q", event)
		}
	}
	for _, filter := range slices.Concat(s.Teams, s.Games) {
		if strings.TrimSpace(filter) == "" {
			return fmt.Errorf("team and game filters cannot be empty")
		}
	}
	return nil
}

func (e Endpoint) validate() error {
	if strings.TrimSpace(e.Recipient) == "" {
		return fmt.Errorf("set recipient")
	}
	switch e.Type {
	case "gotify":
		if !httpURL(e.Recipient) {
			return fmt.Errorf("recipient must be the Gotify base URL without credentials, a query, or a fragment")
		}
	case "webhook":
		address, err := url.Parse(e.Recipient)
		if err != nil || !validHTTP(address) {
			return fmt.Errorf("recipient must be an HTTP or HTTPS URL")
		}
	case "telegram":
		if id, err := strconv.ParseInt(e.Recipient, 10, 64); err != nil || id == 0 {
			return fmt.Errorf("recipient must be a numeric Telegram chat ID")
		}
	case "whatsapp", "discord", "slack", "pushover", "pushbullet":
	default:
		return fmt.Errorf("unknown endpoint type %q", e.Type)
	}
	return nil
}

func (e Endpoint) Credential() (string, error) {
	token := e.Token
	if e.TokenEnv != "" {
		token = os.Getenv(e.TokenEnv)
	}
	if strings.TrimSpace(token) == "" {
		return "", fmt.Errorf("set token or a populated token_env")
	}
	return token, nil
}

func httpURL(raw string) bool {
	address, err := url.Parse(raw)
	return err == nil && validHTTP(address) && address.User == nil && address.RawQuery == ""
}

func validHTTP(address *url.URL) bool {
	return (address.Scheme == "http" || address.Scheme == "https") && address.Hostname() != "" && address.Fragment == ""
}
