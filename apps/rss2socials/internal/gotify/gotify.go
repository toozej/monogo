// Package gotify provides functionality for sending error notifications to Gotify instances.
// It includes utilities for logging failures and sending HTTP requests to the Gotify API.
package gotify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"log/slog"

	"github.com/toozej/monogo/apps/rss2socials/internal/config"
)

// LogFailure logs the error and sends a notification to the Gotify instance.
func LogFailure(message string, err error, conf *config.Config) {
	LogFailureContext(context.Background(), message, err, conf)
}

// LogFailureContext logs an error and sends the optional Gotify notification
// using ctx so application shutdown does not wait for an unrelated request.
func LogFailureContext(ctx context.Context, message string, err error, conf *config.Config) {
	slog.Info(fmt.Sprintf("%s: %s", message, err))
	if conf.GotifyURL != "" && conf.GotifyToken != "" {
		if err := SendGotifyNotificationContext(ctx, conf, message, err.Error()); err != nil {
			slog.Info(fmt.Sprintf("Error sending Gotify notification: %s", err))
		}
	}
}

// LogSuccess logs a success message and sends a notification to the Gotify instance
// when GotifyNotifyOnSuccess is enabled.
func LogSuccess(message string, conf *config.Config) {
	LogSuccessContext(context.Background(), message, conf)
}

// LogSuccessContext logs a success and sends the optional Gotify notification
// using ctx so application shutdown can cancel the request.
func LogSuccessContext(ctx context.Context, message string, conf *config.Config) {
	slog.Info(message)
	if conf.GotifyNotifyOnSuccess && conf.GotifyURL != "" && conf.GotifyToken != "" {
		if err := SendGotifyNotificationContext(ctx, conf, "rss2socials success", message); err != nil {
			slog.Info(fmt.Sprintf("Error sending Gotify success notification: %s", err))
		}
	}
}

// SendGotifyNotification sends a notification to Gotify.
func SendGotifyNotification(conf *config.Config, title, message string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return SendGotifyNotificationContext(ctx, conf, title, message)
}

func SendGotifyNotificationContext(ctx context.Context, conf *config.Config, title, message string) error {
	// sendGotifyNotification sends a notification to the Gotify instance using the provided configuration.
	// It marshals the notification data as JSON and posts it via HTTP.
	if conf.GotifyURL == "" || conf.GotifyToken == "" {
		return errors.New("gotify URL or token is not configured")
	}

	notification := map[string]interface{}{
		"title":    title,
		"message":  message,
		"priority": 5,
	}

	jsonData, err := json.Marshal(notification)
	if err != nil {
		return fmt.Errorf("failed to marshal Gotify notification: %w", err)
	}

	endpoint, err := url.Parse(conf.GotifyURL)
	if err != nil || endpoint.Host == "" || (endpoint.Scheme != "http" && endpoint.Scheme != "https") {
		return errors.New("gotify URL must be an absolute HTTP(S) URL")
	}
	endpoint.Path = strings.TrimRight(endpoint.Path, "/") + "/message"
	query := endpoint.Query()
	query.Set("token", conf.GotifyToken)
	endpoint.RawQuery = query.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.String(), bytes.NewReader(jsonData))
	if err != nil {
		return fmt.Errorf("failed to create Gotify request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req) // #nosec G704 -- GotifyURL is from config, not user input
	if err != nil {
		return fmt.Errorf("failed to send Gotify request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("gotify returned non-OK status: %s", resp.Status)
	}

	return nil
}
