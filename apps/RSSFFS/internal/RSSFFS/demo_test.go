package RSSFFS

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDemo(t *testing.T) {
	const origin = "http://news.example.org"
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Log("Check", origin+r.URL.Path)
		if r.URL.Path != "/feed" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/rss+xml")
		if _, err := fmt.Fprint(w, `<rss version="2.0"><channel><title>Local News</title></channel></rss>`); err != nil {
			t.Error(err)
		}
	}))
	defer site.Close()

	// Route the sample domain to the fixture for this test only.
	lookup, dial := lookupIPAddr, networkDialer
	defer func() { lookupIPAddr, networkDialer = lookup, dial }()
	lookupIPAddr = func(context.Context, string) ([]net.IPAddr, error) {
		return []net.IPAddr{{IP: net.ParseIP("192.0.2.1")}}, nil
	}
	networkDialer = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, site.Listener.Addr().String())
	}
	feeds, err := discoverFeeds(t.Context(), origin, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(feeds) != 1 || feeds[0] != origin+"/feed" {
		t.Fatalf("Unexpected feeds: %v", feeds)
	}
	t.Log("Feed to add to your reader:", feeds[0])
}
