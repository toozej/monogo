package delivery

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"go.mau.fi/whatsmeow"

	"github.com/toozej/monogo/apps/sports2messenger/internal/config"
)

func TestWebhookDeliveryAndRedaction(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s", r.Method)
		}
		var msg map[string]string
		if err := json.NewDecoder(r.Body).Decode(&msg); err != nil {
			t.Error(err)
		}
		if msg["subject"] != "Goal" || msg["message"] != "Seattle 1–0 Boston" {
			t.Errorf("payload = %v", msg)
		}
		if r.URL.Path == "/private-credential" {
			w.WriteHeader(http.StatusForbidden)
		}
	}))
	defer server.Close()
	for _, path := range []string{"/ok", "/private-credential"} {
		sender, err := New(config.Endpoint{Type: "webhook", Recipient: server.URL + path}, server.Client(), nil)
		if err != nil {
			t.Fatal(err)
		}
		err = sender.Send(t.Context(), "Goal", "Seattle 1–0 Boston")
		if path == "/ok" && err != nil || path != "/ok" && (err == nil || strings.Contains(err.Error(), "private-credential")) {
			t.Fatalf("unexpected delivery error for %s: %v", path, err)
		}
	}
}

func TestGotifyDelivery(t *testing.T) {
	const token = "test-app-token"
	t.Setenv("GOTIFY_APP_TOKEN", token)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.Header.Get("X-Gotify-Key") != token ||
			r.Header.Get("Content-Type") != "application/json" || r.URL.RawQuery != "" {
			t.Errorf("unexpected Gotify request: %s %s", r.Method, r.URL)
		}
		var msg struct {
			Title, Message string
			Priority       int
		}
		if err := json.NewDecoder(r.Body).Decode(&msg); err != nil {
			t.Error(err)
		}
		if msg.Title != "Final score" || msg.Message != "Seattle 3–1 Boston" || msg.Priority != 5 {
			t.Errorf("Gotify message = %+v", msg)
		}
		switch r.URL.Path {
		case "/push/message":
			w.WriteHeader(http.StatusOK)
		case "/reject/message":
			http.Error(w, token, http.StatusUnauthorized)
		case "/redirect/message":
			http.Redirect(w, r, "/push/message", http.StatusTemporaryRedirect)
		default:
			t.Errorf("unexpected path: %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	for _, path := range []string{"/push/", "/reject", "/redirect"} {
		sender, err := New(config.Endpoint{Type: "gotify", Recipient: server.URL + path, TokenEnv: "GOTIFY_APP_TOKEN"}, server.Client(), nil)
		if err != nil {
			t.Fatal(err)
		}
		err = sender.Send(t.Context(), "Final score", "Seattle 3–1 Boston")
		if path == "/push/" && err != nil || path != "/push/" && (err == nil || strings.Contains(err.Error(), token)) {
			t.Errorf("Gotify delivery to %s: %v", path, err)
		}
	}
}

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestTelegramAndDiscordDelivery(t *testing.T) {
	for _, tc := range []struct {
		kind, host, recipient, result string
		check                         func(*testing.T, *http.Request)
	}{
		{"telegram", "api.telegram.org", "-100123", `{"ok":true,"result":{}}`, func(t *testing.T, r *http.Request) {
			if err := r.ParseForm(); err != nil {
				t.Fatal(err)
			}
			if got := r.Form.Get("text"); got != "Score\nA &amp; B @everyone" || r.Form.Get("chat_id") != "-100123" {
				t.Fatalf("Telegram payload = %v", r.Form)
			}
		}},
		{"discord", "discord.com", "123", `{"id":"42"}`, func(t *testing.T, r *http.Request) {
			var msg map[string]any
			if err := json.NewDecoder(r.Body).Decode(&msg); err != nil {
				t.Fatal(err)
			}
			if msg["content"] != "Score\nA & B ＠everyone" || r.Header.Get("Authorization") != "Bot test-token" ||
				!strings.HasSuffix(r.URL.Path, "/channels/123/messages") {
				t.Fatalf("Discord payload = %v, path = %s", msg, r.URL.Path)
			}
		}},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			client := &http.Client{Transport: transportFunc(func(req *http.Request) (*http.Response, error) {
				if req.URL.Host != tc.host {
					t.Fatalf("host = %s, want %s", req.URL.Host, tc.host)
				}
				tc.check(t, req)
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(tc.result)), Header: make(http.Header)}, nil
			})}
			sender, err := New(config.Endpoint{Type: tc.kind, Recipient: tc.recipient, Token: "test-token"}, client, nil)
			if err != nil {
				t.Fatal(err)
			}
			if err := sender.Send(t.Context(), "Score", "A & B @everyone"); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if err := sender.Send(ctx, "Score", "canceled"); !errors.Is(err, context.Canceled) {
				t.Fatalf("canceled send = %v", err)
			}
		})
	}
}

func TestAdapterConfiguration(t *testing.T) {
	for _, kind := range []string{"slack", "pushover", "pushbullet"} {
		if _, err := New(config.Endpoint{Type: kind, Recipient: "destination", Token: "test-token"}, http.DefaultClient, nil); err != nil {
			t.Errorf("configure %s: %v", kind, err)
		}
	}
	for _, endpoint := range []config.Endpoint{
		{Type: "slack", TokenEnv: "TEST_UNSET_TOKEN", Recipient: "destination"},
		{Type: "telegram", Token: "test-token", Recipient: "invalid"},
		{Type: "unknown", Token: "test-token", Recipient: "destination"},
	} {
		t.Setenv("TEST_UNSET_TOKEN", "")
		if _, err := New(endpoint, http.DefaultClient, nil); err == nil {
			t.Errorf("configured invalid %s endpoint", endpoint.Type)
		}
	}
}

func TestWhatsAppSessionAndRecipients(t *testing.T) {
	dir := t.TempDir()
	for range 2 {
		w, err := OpenWhatsApp(t.Context(), dir)
		if err != nil {
			t.Fatal(err)
		}
		sender, err := New(config.Endpoint{Type: "whatsapp", Recipient: "+12065550100"}, http.DefaultClient, w)
		if err != nil {
			t.Fatal(err)
		}
		if err := sender.Send(t.Context(), "Goal", "Score"); err == nil || !strings.Contains(err.Error(), "pair-whatsapp") {
			t.Fatalf("unlinked session: %v", err)
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
	}
	for input, want := range map[string]string{
		"+12065550100":   "12065550100@s.whatsapp.net",
		"12345-678@g.us": "12345-678@g.us",
		"123@lid":        "123@lid",
	} {
		jid, err := recipientJID(input)
		if err != nil || jid.String() != want {
			t.Errorf("recipient %q = %q, error = %v", input, jid.String(), err)
		}
	}
	for _, address := range []string{"invalid", "123:2@s.whatsapp.net", "123@broadcast"} {
		if _, err := recipientJID(address); err == nil {
			t.Errorf("accepted %q", address)
		}
	}
}

func TestPairingOutput(t *testing.T) {
	events := make(chan whatsmeow.QRChannelItem, 2)
	events <- whatsmeow.QRChannelItem{Event: whatsmeow.QRChannelEventCode, Code: "test-pairing-code"}
	events <- whatsmeow.QRChannelSuccess
	close(events)
	var out strings.Builder
	if err := showQR(t.Context(), &out, events); err != nil ||
		!strings.Contains(out.String(), "Linked devices") || strings.Contains(out.String(), "WhatsApp is linked") {
		t.Fatalf("pairing output = %q, error = %v", out.String(), err)
	}
	if err := showQR(t.Context(), io.Discard, events); err == nil {
		t.Fatal("closed pairing session succeeded")
	}
	timeout := make(chan whatsmeow.QRChannelItem, 1)
	timeout <- whatsmeow.QRChannelTimeout
	if err := showQR(t.Context(), io.Discard, timeout); err == nil || !strings.Contains(err.Error(), "before displaying a QR code") ||
		errors.Is(err, errPairingExpired) {
		t.Fatalf("pairing timeout = %v", err)
	}
	expired := make(chan whatsmeow.QRChannelItem, 2)
	expired <- whatsmeow.QRChannelItem{Event: whatsmeow.QRChannelEventCode, Code: "expired-pairing-code"}
	expired <- whatsmeow.QRChannelTimeout
	if err := showQR(t.Context(), io.Discard, expired); !errors.Is(err, errPairingExpired) {
		t.Fatalf("expired QR code = %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := showQR(ctx, io.Discard, timeout); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled pairing = %v", err)
	}
}

func TestPairingRefreshesTheQRWithinThreeMinutes(t *testing.T) {
	for _, link := range []bool{true, false} {
		name := "deadline"
		if link {
			name = "links after refresh"
		}
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				start := time.Now()
				deadline := start.Add(3 * time.Minute)
				var output strings.Builder
				attempts := 0
				err := pairWithinLimit(t.Context(), &output, func(ctx context.Context, _ io.Writer) error {
					attempts++
					if got, ok := ctx.Deadline(); !ok || !got.Equal(deadline) {
						t.Fatalf("pairing attempt %d deadline = %v, want %v", attempts, got, deadline)
					}
					if attempts == 1 {
						time.Sleep(160 * time.Second)
						return errPairingExpired
					}
					if link {
						return nil
					}
					<-ctx.Done()
					return ctx.Err()
				})
				if attempts != 2 || !strings.Contains(output.String(), "fresh code") {
					t.Fatalf("pairing made %d attempts, output = %q", attempts, output.String())
				}
				if link && err != nil {
					t.Fatalf("link after refresh: %v", err)
				}
				if !link && (!errors.Is(err, errPairingDeadline) || !time.Now().Equal(deadline)) {
					t.Fatalf("pairing stopped after %v with %v", time.Since(start), err)
				}
			})
		})
	}
}
