package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const sampleYAML = `poll_interval: 2m
state_dir: ./from-yaml
endpoints:
  bot: {type: telegram, recipient: "-10042", token_env: TEST_BOT_TOKEN}
users:
  - id: alex
    endpoints: [bot]
    timezone: America/Los_Angeles
    digest_time: "08:15"
    digest_leagues: [basketball/nba]
    live:
      - league: hockey/nhl
        teams: [SEA]
        games: ["123"]
`

func TestLoadPrecedence(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile("local.yaml", []byte(sampleYAML), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(".env", []byte("SPORTS2MESSENGER_STATE_DIR=./from-dotenv\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SPORTS2MESSENGER_CONFIG", "local.yaml")
	t.Setenv("SPORTS2MESSENGER_POLL_INTERVAL", "3m")
	t.Setenv("SPORTS2MESSENGER_STATE_DIR", "./from-env")
	t.Setenv("TEST_BOT_TOKEN", "token-from-env")
	c, err := Load(map[string]string{"poll-interval": "4m"})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Prepare(); err != nil {
		t.Fatal(err)
	}
	u := c.Users[0]
	token, err := c.Endpoints["bot"].Credential()
	if err != nil || token != "token-from-env" || c.Interval != 4*time.Minute || c.StateDir != "./from-env" ||
		u.DigestMinute != 495 || u.Location.String() != "America/Los_Angeles" || len(u.Live[0].Events) != 3 {
		t.Fatalf("wrong precedence or user settings: %+v, %v", c, err)
	}
}

func TestInlineConfiguration(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("SPORTS2MESSENGER_USERS", `[{id: env, endpoints: [adviser]}]`)
	t.Setenv("SPORTS2MESSENGER_ENDPOINTS", `{"adviser":{"type":"webhook","recipient":"https://example.org/hook"}}`)
	c, err := Load(map[string]string{
		"users": `[{id: flag, endpoints: [adviser], live: [{league: soccer/eng.1, events: [goal]}]}]`,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Prepare(); err != nil || c.Users[0].ID != "flag" || c.Users[0].Location != time.UTC {
		t.Fatalf("configuration = %+v, error = %v", c, err)
	}
}

func TestLoadErrors(t *testing.T) {
	for _, tc := range []struct {
		flags map[string]string
		want  string
	}{
		{map[string]string{"config": filepath.Join(t.TempDir(), "missing")}, "config file"},
		{map[string]string{"users": "[invalid"}, "users override"},
		{map[string]string{"endpoints": "not a map"}, "endpoints override"},
	} {
		if _, err := Load(tc.flags); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("error = %v, want %s", err, tc.want)
		}
	}
}

func TestInvalidConfiguration(t *testing.T) {
	for _, tc := range []struct {
		name, want string
		change     func(*Config)
	}{
		{"bad API URL", "api_url", func(c *Config) { c.APIURL = "file:///bad" }},
		{"bad interval", "poll_interval", func(c *Config) { c.PollInterval = "0s" }},
		{"no users", "at least one user", func(c *Config) { c.Users = nil }},
		{"duplicate user", "unique", func(c *Config) { c.Users = append(c.Users, c.Users[0]) }},
		{"no endpoints", "one endpoint", func(c *Config) { c.Users[0].Endpoints = nil }},
		{"unknown endpoint", "does not exist", func(c *Config) { c.Users[0].Endpoints = []string{"missing"} }},
		{"invalid recipient", "set recipient", func(c *Config) { c.Endpoints["bot"] = Endpoint{Type: "slack"} }},
		{"invalid type", "unknown endpoint type", func(c *Config) { c.Endpoints["bot"] = Endpoint{Type: "fax", Recipient: "123"} }},
		{"invalid webhook", "HTTP or HTTPS", func(c *Config) { c.Endpoints["bot"] = Endpoint{Type: "webhook", Recipient: "invalid"} }},
		{"invalid Gotify URL", "Gotify base URL", func(c *Config) {
			c.Endpoints["bot"] = Endpoint{Type: "gotify", Recipient: "https://example.org?token=secret"}
		}},
		{"invalid telegram", "numeric", func(c *Config) { c.Endpoints["bot"] = Endpoint{Type: "telegram", Recipient: "invalid"} }},
		{"invalid timezone", "unknown time zone", func(c *Config) { c.Users[0].Timezone = "invalid" }},
		{"invalid digest time", "HH:MM", func(c *Config) { c.Users[0].DigestTime = "27:45" }},
		{"invalid digest league", "invalid league", func(c *Config) { c.Users[0].DigestLeagues = []string{"../unwanted"} }},
		{"invalid live league", "invalid league", func(c *Config) { c.Users[0].Live[0].League = "NHL" }},
		{"invalid event", "unknown live event", func(c *Config) { c.Users[0].Live[0].Events = []string{"kickoff"} }},
		{"goals for basketball", "goal requires", func(c *Config) {
			c.Users[0].Live[0] = Subscription{League: "basketball/nba", Events: []string{Goal}}
		}},
		{"empty filter", "cannot be empty", func(c *Config) { c.Users[0].Live[0].Teams = []string{""} }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := Config{APIURL: "https://example.org/api", PollInterval: "1m", StateDir: t.TempDir(),
				Endpoints: map[string]Endpoint{"bot": {Type: "whatsapp", Recipient: "+12065550100"}},
				Users:     []User{{ID: "user", Endpoints: []string{"bot"}, Live: []Subscription{{League: "hockey/nhl"}}}}}
			tc.change(&c)
			if err := c.Prepare(); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want %q", err, tc.want)
			}
		})
	}
}
