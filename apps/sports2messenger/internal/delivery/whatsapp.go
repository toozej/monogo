package delivery

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/skip2/go-qrcode"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waCompanionReg"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/store/sqlstore"
	"go.mau.fi/whatsmeow/types"
	"google.golang.org/protobuf/proto"
	_ "modernc.org/sqlite" // Register a pure Go SQLite driver.
)

type WhatsApp struct {
	client           whatsAppClient
	store            *sqlstore.Container
	device           *store.Device
	lifetime         context.Context
	cancelConnection context.CancelFunc
	login            *whatsAppLogin
}

type whatsAppClient interface {
	AddEventHandler(whatsmeow.EventHandler) uint32
	ConnectContext(context.Context) error
	Disconnect()
	GetQRChannel(context.Context) (<-chan whatsmeow.QRChannelItem, error)
	IsConnected() bool
	SendMessage(context.Context, types.JID, *waE2E.Message, ...whatsmeow.SendRequestExtra) (whatsmeow.SendResponse, error)
}

var setWhatsAppDeviceName = sync.OnceFunc(func() {
	store.DeviceProps.Os = proto.String("sports2messenger")
	store.DeviceProps.PlatformType = waCompanionReg.DeviceProps_DESKTOP.Enum()
})

func OpenWhatsApp(ctx context.Context, dir string) (*WhatsApp, error) {
	path, err := filepath.Abs(filepath.Join(dir, "whatsapp.sqlite"))
	if err != nil {
		return nil, err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600) // #nosec G304 -- The operator selects the private state directory.
	if err != nil {
		return nil, err
	}
	if err := file.Close(); err != nil {
		return nil, err
	}
	address := url.URL{Scheme: "file", Path: filepath.ToSlash(path), RawQuery: "_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)"}
	db, err := sql.Open("sqlite", address.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	container := sqlstore.NewWithDB(db, "sqlite", nil)
	if err := container.Upgrade(ctx); err != nil {
		_ = container.Close()
		return nil, err
	}
	device, err := container.GetFirstDevice(ctx)
	if err != nil {
		_ = container.Close()
		return nil, err
	}
	setWhatsAppDeviceName()
	w := &WhatsApp{store: container, device: device, lifetime: ctx}
	w.useClient(whatsmeow.NewClient(device, nil), device.ID != nil)
	return w, nil
}

func (w *WhatsApp) useClient(client whatsAppClient, linked bool) {
	w.client = client
	w.login = &whatsAppLogin{linked: linked, changed: make(chan struct{})}
	client.AddEventHandler(w.login.observe)
}

func (w *WhatsApp) Close() error {
	w.disconnect()
	return w.store.Close()
}

func (w *WhatsApp) IsLinked() bool {
	return w.login.isLinked()
}

const pairingTimeout = 3 * time.Minute

var (
	errPairingExpired  = errors.New("WhatsApp QR session expired")
	errPairingDeadline = errors.New("WhatsApp pairing timed out after 3 minutes")
)

func (w *WhatsApp) Pair(ctx context.Context, output io.Writer) error {
	if w.IsLinked() {
		return pairWithinLimit(ctx, output, func(ctx context.Context, output io.Writer) error {
			if err := w.connect(ctx); err != nil {
				return err
			}
			return w.waitForSignIn(ctx, output)
		})
	}
	return pairWithinLimit(ctx, output, w.pairAttempt)
}

func pairWithinLimit(ctx context.Context, output io.Writer, attempt func(context.Context, io.Writer) error) error {
	ctx, cancel := context.WithTimeoutCause(ctx, pairingTimeout, errPairingDeadline)
	defer cancel()
	for ctx.Err() == nil {
		err := attempt(ctx, output)
		if err == nil {
			return nil
		}
		if ctx.Err() != nil {
			break
		}
		if !errors.Is(err, errPairingExpired) {
			return err
		}
		if _, err := fmt.Fprintln(output, "That QR session expired. Wait for a fresh code."); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
		}
	}
	return context.Cause(ctx)
}

func (w *WhatsApp) pairAttempt(ctx context.Context, output io.Writer) (err error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer func() {
		if err != nil {
			w.disconnect()
		}
		if errors.Is(err, errPairingExpired) {
			w.useClient(whatsmeow.NewClient(w.device, nil), false)
		}
	}()
	events, err := w.client.GetQRChannel(ctx)
	if err != nil {
		return err
	}
	if err := w.connect(ctx); err != nil {
		return err
	}
	if err := showQR(ctx, output, events); err != nil {
		return err
	}
	// WhatsApp reconnects after accepting the QR code. Keep this same client and
	// wait for its Connected event before the monitor tries to send anything.
	return w.waitForSignIn(ctx, output)
}

func (w *WhatsApp) waitForSignIn(ctx context.Context, output io.Writer) error {
	if _, err := fmt.Fprintln(output, "Waiting for WhatsApp to finish signing in."); err != nil {
		return err
	}
	if err := w.login.wait(ctx); err != nil {
		return err
	}
	_, err := fmt.Fprintln(output, "WhatsApp is linked and signed in.")
	return err
}

func showQR(ctx context.Context, output io.Writer, events <-chan whatsmeow.QRChannelItem) error {
	displayed := false
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case event, ok := <-events:
			if !ok {
				return errors.New("WhatsApp closed the pairing session")
			}
			switch event.Event {
			case whatsmeow.QRChannelEventCode:
				code, err := qrcode.New(event.Code, qrcode.Medium)
				if err != nil {
					return err
				}
				if _, err := fmt.Fprintln(output, "Open WhatsApp on your phone. Select Linked devices > Link a device.\nScan this QR code.\n"+code.ToSmallString(false)); err != nil {
					return err
				}
				displayed = true
			case whatsmeow.QRChannelSuccess.Event:
				return nil
			case whatsmeow.QRChannelTimeout.Event:
				if displayed {
					return errPairingExpired
				}
				return errors.New("WhatsApp timed out before displaying a QR code")
			default:
				return fmt.Errorf("WhatsApp pairing ended with status %q", event.Event)
			}
		}
	}
}

var phoneNumber = regexp.MustCompile(`^[1-9][0-9]{6,14}$`)

func recipientJID(recipient string) (types.JID, error) {
	if phone := strings.TrimPrefix(recipient, "+"); phoneNumber.MatchString(phone) {
		return types.NewJID(phone, types.DefaultUserServer), nil
	}
	jid, err := types.ParseJID(recipient)
	if err == nil && jid.User != "" && jid.Device == 0 && jid.RawAgent == 0 {
		switch jid.Server {
		case types.DefaultUserServer, types.GroupServer, types.HiddenUserServer:
			return jid, nil
		}
	}
	return types.EmptyJID, errors.New("use an international phone number or a WhatsApp user or group JID")
}

func (w *WhatsApp) Recipient(recipient string) (Sender, error) {
	jid, err := recipientJID(recipient)
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context, subject, body string) error {
		if !w.IsLinked() {
			return errors.New("link the device with pair-whatsapp")
		}
		if err := w.connect(ctx); err != nil {
			return err
		}
		if err := w.login.wait(ctx); err != nil {
			return fmt.Errorf("wait for WhatsApp sign-in: %w", err)
		}
		_, err := w.client.SendMessage(ctx, jid, &waE2E.Message{Conversation: proto.String(subject + "\n" + body)})
		return err
	}, nil
}
