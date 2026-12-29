package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/toozej/monogo/apps/go-castctl/internal/castor"
)

func TestDemo(t *testing.T) {
	tv := castor.Device{Name: "Living room", Type: "chromecast", Address: "192.0.2.10"}
	service := &fakeService{devices: []castor.Device{tv}}
	handler := testServer(service).Handler()
	list := httptest.NewRecorder()
	handler.ServeHTTP(list, httptest.NewRequest(http.MethodGet, "/devices", nil))
	t.Logf("GET /devices found a simulated TV: %s", list.Body.String())
	if list.Code != http.StatusOK || !strings.Contains(list.Body.String(), tv.Name) {
		t.Fatal("Device discovery failed")
	}
	const page = "https://example.org/watch"
	body, err := json.Marshal(request{URL: page, Device: tv})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/send", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	sent := httptest.NewRecorder()
	handler.ServeHTTP(sent, req)
	t.Logf("POST /send to %s: %s", tv.Name, body)
	if sent.Code != http.StatusAccepted || len(service.sendCalls) != 1 || service.sendCalls[0].URL != page {
		t.Fatal("Expected one request to the simulated TV")
	}
}
