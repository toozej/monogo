package delivery

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/types/events"
)

func (w *WhatsApp) connect(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if w.client.IsConnected() {
		return nil
	}
	if w.cancelConnection != nil {
		w.cancelConnection()
	}
	w.login.reset()
	// Limit the dial with the caller's context. Once the dial succeeds, the
	// socket and WhatsApp's automatic reconnect use the app's lifetime.
	connection, cancel := context.WithCancel(w.lifetime)
	stop := context.AfterFunc(ctx, cancel)
	err := w.client.ConnectContext(connection)
	if !stop() || ctx.Err() != nil {
		cancel()
		return ctx.Err()
	}
	if err != nil {
		cancel()
		if errors.Is(err, whatsmeow.ErrAlreadyConnected) {
			return nil
		}
		return fmt.Errorf("connect to WhatsApp: %w", err)
	}
	w.cancelConnection = cancel
	return nil
}

func (w *WhatsApp) disconnect() {
	if w.cancelConnection != nil {
		w.cancelConnection()
		w.cancelConnection = nil
	}
	w.client.Disconnect()
}

type whatsAppLogin struct {
	mu      sync.Mutex
	linked  bool
	ready   bool
	err     error
	changed chan struct{}
}

func (s *whatsAppLogin) isLinked() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.linked
}

func (s *whatsAppLogin) reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ready, s.err = false, nil
	s.notify()
}

func (s *whatsAppLogin) observe(event any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch e := event.(type) {
	case *events.PairSuccess:
		s.linked = true
	case *events.Connected:
		s.ready, s.err = true, nil
	case *events.Disconnected:
		s.ready = false
	case *events.LoggedOut:
		s.linked, s.ready = false, false
		s.err = errors.New("WhatsApp logged out. Run pair-whatsapp to link again")
	case events.PermanentDisconnect:
		s.ready = false
		s.err = fmt.Errorf("WhatsApp disconnected: %s", e.PermanentDisconnectDescription())
	default:
		return
	}
	s.notify()
}

func (s *whatsAppLogin) notify() {
	close(s.changed)
	s.changed = make(chan struct{})
}

func (s *whatsAppLogin) wait(ctx context.Context) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		s.mu.Lock()
		ready, err, changed := s.ready, s.err, s.changed
		s.mu.Unlock()
		if ready || err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-changed:
		}
	}
}
