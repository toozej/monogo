package delivery

import (
	"context"
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waCompanionReg"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
)

type whatsAppClientStub struct {
	handler    whatsmeow.EventHandler
	connection context.Context
	qrCodes    chan whatsmeow.QRChannelItem
	connects   int
	sends      int
}

func (c *whatsAppClientStub) AddEventHandler(handler whatsmeow.EventHandler) uint32 {
	c.handler = handler
	return 1
}

func (c *whatsAppClientStub) ConnectContext(ctx context.Context) error {
	c.connection = ctx
	c.connects++
	return ctx.Err()
}

func (*whatsAppClientStub) Disconnect() {}

func (c *whatsAppClientStub) GetQRChannel(_ context.Context) (<-chan whatsmeow.QRChannelItem, error) {
	if c.qrCodes == nil {
		return nil, errors.New("requested a QR code for a saved session")
	}
	return c.qrCodes, nil
}

func (c *whatsAppClientStub) IsConnected() bool {
	return c.connection != nil && c.connection.Err() == nil
}

func (c *whatsAppClientStub) SendMessage(ctx context.Context, _ types.JID, _ *waE2E.Message, _ ...whatsmeow.SendRequestExtra) (whatsmeow.SendResponse, error) {
	c.sends++
	if err := ctx.Err(); err != nil {
		return whatsmeow.SendResponse{}, err
	}
	return whatsmeow.SendResponse{}, c.connection.Err()
}

func TestWhatsAppKeepsThePairedConnectionForSending(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		client := &whatsAppClientStub{qrCodes: make(chan whatsmeow.QRChannelItem, 2)}
		w := &WhatsApp{lifetime: t.Context()}
		w.useClient(client, false)
		defer w.disconnect()
		sender, err := w.Recipient("+15035550100")
		if err != nil {
			t.Fatal(err)
		}
		var output strings.Builder
		done := make(chan error, 1)
		go func() { done <- w.Pair(t.Context(), &output) }()
		synctest.Wait()

		client.qrCodes <- whatsmeow.QRChannelItem{Event: whatsmeow.QRChannelEventCode, Code: "pairing-code"}
		client.handler(&events.PairSuccess{})
		client.qrCodes <- whatsmeow.QRChannelSuccess
		synctest.Wait()
		select {
		case err := <-done:
			t.Fatalf("pairing finished before sign-in: %v", err)
		default:
		}
		if !strings.Contains(output.String(), "Waiting for WhatsApp") ||
			strings.Contains(output.String(), "is linked and signed in") {
			t.Fatalf("unexpected output before login: %q", output.String())
		}

		// Sign-in may take longer than the monitor's 15-second send deadline.
		time.Sleep(30 * time.Second)
		client.handler(&events.Disconnected{})
		client.handler(&events.Connected{})
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(output.String(), "WhatsApp is linked and signed in.") {
			t.Fatalf("missing sign-in confirmation: %q", output.String())
		}

		for range 2 {
			sendCtx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
			err := sender.Send(sendCtx, "Score", "Portland 1–0 Seattle")
			cancel()
			if err != nil {
				t.Fatal(err)
			}
		}
		if client.connects != 1 || client.sends != 2 || client.connection.Err() != nil {
			t.Fatalf("connects = %d, sends = %d, connection error = %v", client.connects, client.sends, client.connection.Err())
		}
	})
}

func TestWhatsAppSavedSessionWaitsForSignIn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		client := &whatsAppClientStub{}
		w := &WhatsApp{lifetime: t.Context()}
		w.useClient(client, true)
		defer w.disconnect()
		var output strings.Builder
		done := make(chan error, 1)
		go func() { done <- w.Pair(t.Context(), &output) }()
		synctest.Wait()
		select {
		case err := <-done:
			t.Fatalf("saved session returned before sign-in: %v", err)
		default:
		}
		client.handler(&events.Connected{})
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		if client.connects != 1 || strings.Contains(output.String(), "QR code") {
			t.Fatalf("unexpected saved session behavior: connects = %d, output = %q", client.connects, output.String())
		}
	})
}

func TestWhatsAppAdvertisesTheDeviceName(t *testing.T) {
	setWhatsAppDeviceName()
	if store.DeviceProps.GetOs() != "sports2messenger" || store.DeviceProps.GetPlatformType() != waCompanionReg.DeviceProps_DESKTOP {
		t.Fatalf("WhatsApp device name = %q, platform = %s", store.DeviceProps.GetOs(), store.DeviceProps.GetPlatformType())
	}
}
