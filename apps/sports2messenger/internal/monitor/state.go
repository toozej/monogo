// Package monitor compares scoreboards and delivers alerts for subscriptions.
package monitor

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/toozej/monogo/apps/sports2messenger/internal/sports"
)

type snapshot struct {
	Game    sports.Game
	Seen    time.Time
	Started bool
}

type message struct {
	User, Endpoint, Subject, Body string
	Created                       time.Time
	Startup                       bool `json:",omitempty"`
}

type state struct {
	Games   map[string]snapshot
	Digests map[string]string
	Pending []message
}

func loadState(path string) (state, error) {
	s := state{Games: make(map[string]snapshot), Digests: make(map[string]string)}
	if path == "" {
		return s, nil
	}
	data, err := os.ReadFile(path) // #nosec G304 -- The operator selects the private state directory.
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return state{}, err
	}
	var saved state
	if err := json.Unmarshal(data, &saved); err != nil {
		return state{}, err
	}
	if saved.Games == nil || saved.Digests == nil {
		return state{}, errors.New("state file is missing games or digests")
	}
	return saved, nil
}

func (s state) save(path string) error {
	if path == "" {
		return nil
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".state-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(file.Name()) }()
	err = json.NewEncoder(file).Encode(s)
	if err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}
