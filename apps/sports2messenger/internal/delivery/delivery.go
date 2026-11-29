// Package delivery builds an independent notifier for each configured destination.
package delivery

import (
	"context"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api"
	"github.com/nikoksr/notify"
	"github.com/nikoksr/notify/service/discord"
	webhook "github.com/nikoksr/notify/service/http"
	"github.com/nikoksr/notify/service/pushbullet"
	"github.com/nikoksr/notify/service/pushover"
	"github.com/nikoksr/notify/service/slack"
	"github.com/nikoksr/notify/service/telegram"

	"github.com/toozej/monogo/apps/sports2messenger/internal/config"
)

type Sender func(ctx context.Context, subject, body string) error

func (s Sender) Send(ctx context.Context, subject, body string) error {
	return s(ctx, subject, body)
}

func New(endpoint config.Endpoint, client *http.Client, whatsapp *WhatsApp) (notify.Notifier, error) {
	if endpoint.Type == "whatsapp" {
		return whatsapp.Recipient(endpoint.Recipient)
	}
	service, err := notifyService(endpoint, client)
	if err != nil {
		return nil, err
	}
	return Sender(func(ctx context.Context, subject, body string) error {
		switch endpoint.Type {
		case "telegram":
			subject, body = html.EscapeString(subject), html.EscapeString(body)
		case "discord":
			subject, body = unmention(subject), unmention(body)
		}
		if err := service.Send(ctx, subject, body); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			// Some adapters put credentials or webhook URLs in their errors.
			return fmt.Errorf("%s rejected the message or the request failed", endpoint.Type)
		}
		return nil
	}), nil
}

func notifyService(endpoint config.Endpoint, client *http.Client) (notify.Notifier, error) {
	if endpoint.Type == "webhook" {
		service := webhook.New()
		service.WithClient(client)
		service.AddReceiversURLs(endpoint.Recipient)
		return service, nil
	}
	token, err := endpoint.Credential()
	if err != nil {
		return nil, err
	}
	switch endpoint.Type {
	case "gotify":
		address, err := url.JoinPath(endpoint.Recipient, "message")
		if err != nil {
			return nil, errors.New("invalid Gotify base URL")
		}
		gotifyClient := *client
		// Send the application token only to the configured Gotify URL.
		gotifyClient.CheckRedirect = func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		}
		service := webhook.New()
		service.WithClient(&gotifyClient)
		service.AddReceivers(&webhook.Webhook{
			URL:         address,
			Method:      http.MethodPost,
			ContentType: "application/json",
			Header:      http.Header{"X-Gotify-Key": {token}},
			BuildPayload: func(subject, body string) any {
				return map[string]any{"title": subject, "message": body, "priority": 5}
			},
		})
		return service, nil
	case "discord":
		service := discord.New()
		session := discord.DefaultSession()
		session.Client = client
		service.SetClient(session)
		if err := service.AuthenticateWithBotToken(token); err != nil {
			return nil, errors.New("cannot configure Discord bot")
		}
		service.AddReceivers(endpoint.Recipient)
		return service, nil
	case "telegram":
		id, err := strconv.ParseInt(endpoint.Recipient, 10, 64)
		if err != nil {
			return nil, errors.New("invalid Telegram chat ID")
		}
		service := new(telegram.Telegram)
		// Sending does not require the startup GetMe request.
		service.SetClient(&tgbotapi.BotAPI{Token: token, Client: client})
		service.AddReceivers(id)
		return service, nil
	case "slack":
		service := slack.New(token)
		service.AddReceivers(endpoint.Recipient)
		return service, nil
	case "pushover":
		service := pushover.New(token)
		service.AddReceivers(endpoint.Recipient)
		return service, nil
	case "pushbullet":
		service := pushbullet.New(token)
		service.AddReceivers(endpoint.Recipient)
		return service, nil
	default:
		return nil, fmt.Errorf("unsupported delivery type %q", endpoint.Type)
	}
}

func unmention(s string) string {
	return strings.ReplaceAll(s, "@", "＠")
}
