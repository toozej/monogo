package notification

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"log/slog"

	"github.com/toozej/monogo/apps/go-find-liquor/internal/config"
)

// GotifyErrorHook forwards error-level application logs to every distinct
// configured Gotify target. It deliberately writes delivery failures to stderr
// rather than slog, preventing an unavailable Gotify server from recursively
// generating more error notifications.
type GotifyErrorHook struct {
	notifiers []*GotifyNotifier
}

// NewGotifyErrorHook builds an error hook from the users' existing notification
// configuration. Non-Gotify notification types are intentionally ignored.
func NewGotifyErrorHook(users []config.UserConfig) *GotifyErrorHook {
	hook := &GotifyErrorHook{}
	seen := make(map[string]struct{})
	for _, user := range users {
		for _, target := range user.Notifications {
			if !strings.EqualFold(target.Type, "gotify") {
				continue
			}
			token := strings.TrimSpace(target.Credential["token"])
			endpoint := strings.TrimSpace(target.Endpoint)
			if endpoint == "" || token == "" {
				continue
			}
			key := endpoint + "\x00" + token
			if _, ok := seen[key]; ok {
				continue
			}
			seen[key] = struct{}{}
			hook.notifiers = append(hook.notifiers, NewGotifyNotifier(endpoint, token))
		}
	}
	return hook
}

// Logger forwards errors to Gotify and keeps the application logger's output.
func (h *GotifyErrorHook) Logger(base *slog.Logger) *slog.Logger {
	return slog.New(&gotifyHandler{Handler: base.Handler(), hook: h})
}

type gotifyHandler struct {
	slog.Handler
	hook  *GotifyErrorHook
	cause error
}

func (h *gotifyHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	child := *h
	child.Handler = h.Handler.WithAttrs(attrs)
	for _, attr := range attrs {
		if err, ok := attr.Value.Any().(error); attr.Key == "error" && ok {
			child.cause = err
		}
	}
	return &child
}

func (h *gotifyHandler) WithGroup(name string) slog.Handler {
	child := *h
	child.Handler = h.Handler.WithGroup(name)
	return &child
}

func (h *gotifyHandler) Handle(ctx context.Context, record slog.Record) error {
	if record.Level >= slog.LevelError && len(h.hook.notifiers) > 0 {
		cause := h.cause
		record.Attrs(func(a slog.Attr) bool {
			if err, ok := a.Value.Any().(error); a.Key == "error" && ok {
				cause = err
			}
			return true
		})
		h.hook.notify(record.Message, cause)
	}
	return h.Handler.Handle(ctx, record)
}

func (h *GotifyErrorHook) notify(message string, err error) {
	if err != nil {
		message = fmt.Sprintf("%s: %v", message, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for _, notifier := range h.notifiers {
		if err := notifier.Notify(ctx, "GFL - Error", message); err != nil {
			_, _ = fmt.Fprintf(os.Stderr, "send Gotify error notification: %v\n", err)
		}
	}
}
