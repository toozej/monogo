package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/toozej/monogo/apps/sports2messenger/internal/monitor"
	"github.com/toozej/monogo/pkg/version"
)

func execute(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var output bytes.Buffer
	cmd := newRootCommand()
	cmd.SetOut(&output)
	cmd.SetErr(&output)
	cmd.SetArgs(args)
	err := cmd.ExecuteContext(t.Context())
	return output.String(), err
}

func TestPreviewAndWebhookThroughCLI(t *testing.T) {
	t.Chdir(t.TempDir())
	var greetings, digests, expectedGreetings atomic.Int32
	startupTitle := "sports2messenger " + version.Version + " is on!"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/hockey/nhl/scoreboard":
			if greetings.Load() != expectedGreetings.Load() {
				t.Error("scoreboard request arrived before the startup message")
			}
			yesterday := time.Now().UTC().AddDate(0, 0, -1).Format(time.DateOnly)
			_, _ = fmt.Fprintf(w, `{"events":[{"id":"42","date":%q,"competitions":[{
 "competitors":[{"homeAway":"away","score":"3","team":{"id":"2","displayName":"Seattle"}},
 {"homeAway":"home","score":"1","team":{"id":"1","displayName":"Boston"}}],
 "status":{"period":3,"type":{"name":"STATUS_FINAL","state":"post","completed":true,"shortDetail":"Final"}}
 }]}]}`, yesterday+"T12:00Z")
		case "/hook":
			var msg map[string]string
			if err := json.NewDecoder(r.Body).Decode(&msg); err != nil {
				t.Error(err)
			}
			switch {
			case msg["subject"] == startupTitle &&
				strings.Contains(msg["message"], "Hey traveler!") &&
				strings.Contains(msg["message"], "Daily scores: NHL at 00:00 (UTC)."):
				greetings.Add(1)
			case strings.HasPrefix(msg["subject"], "Scores for ") && strings.Contains(msg["message"], "Seattle 3–1 Boston (Final)"):
				digests.Add(1)
			default:
				t.Errorf("webhook message = %v", msg)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	path := filepath.Join(t.TempDir(), "sports.yaml")
	body := fmt.Sprintf(`endpoints: {web: {type: webhook, recipient: %q}}
users:
  - id: traveler
    endpoints: [web]
    digest_time: "00:00"
    digest_leagues: [hockey/nhl]
`, server.URL+"/hook")
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	args := []string{"--config", path, "--api-url", server.URL, "--state-dir", "private", "--once", "--pair-if-needed"}
	out, err := execute(t, append(args, "--dry-run")...)
	if err != nil || !strings.HasPrefix(out, "[web] "+startupTitle+"\nHey traveler!") ||
		!strings.Contains(out, "[web] Scores for ") || !strings.Contains(out, "Seattle 3–1 Boston (Final)") {
		t.Fatalf("preview = %q, error = %v", out, err)
	}
	if _, err := os.Stat("private"); !os.IsNotExist(err) || greetings.Load()+digests.Load() != 0 {
		t.Fatalf("preview wrote state or sent a message: stat %v, greetings %d, digests %d", err, greetings.Load(), digests.Load())
	}
	for range 2 {
		expectedGreetings.Add(1)
		if _, err := execute(t, args...); err != nil {
			t.Fatal(err)
		}
	}
	if greetings.Load() != 2 || digests.Load() != 1 {
		t.Fatalf("received %d greetings and %d digests", greetings.Load(), digests.Load())
	}
}

func TestPreviewSkipsWhatsAppPairing(t *testing.T) {
	t.Chdir(t.TempDir())
	scoreboard := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"events":[]}`))
	}))
	defer scoreboard.Close()

	out, err := execute(t, "--once", "--dry-run", "--pair-if-needed", "--state-dir", "private",
		"--api-url", scoreboard.URL,
		"--endpoints", `{travel: {type: whatsapp, recipient: "+15035550100"}}`,
		"--users", `[{id: alex, endpoints: [travel], digest_leagues: [hockey/nhl]}]`)
	if err != nil || !strings.Contains(out, "[travel] sports2messenger ") || strings.Contains(out, "Scan this QR code") {
		t.Fatalf("WhatsApp preview = %q, error = %v", out, err)
	}
	if _, err := os.Stat("private"); !os.IsNotExist(err) {
		t.Fatalf("preview created a WhatsApp session directory: %v", err)
	}
}

func TestCLIConfigurationErrorsAndVersion(t *testing.T) {
	t.Chdir(t.TempDir())
	if _, err := execute(t); err == nil || !strings.Contains(err.Error(), "at least one user") {
		t.Fatalf("missing user = %v", err)
	}
	if _, err := execute(t, "--config", "missing"); err == nil {
		t.Fatal("missing configuration file accepted")
	}
	if _, err := execute(t, "pair-whatsapp", "--config", "missing"); err == nil {
		t.Fatal("pairing accepted missing config")
	}
	if _, err := execute(t, "version", "--config", "missing"); err != nil {
		t.Fatalf("version loaded app configuration: %v", err)
	}
}

func TestPollStopsOnCancellation(t *testing.T) {
	m, err := monitor.New(nil, nil, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Millisecond)
	defer cancel()
	if err := poll(ctx, m, time.Hour, false, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
}
