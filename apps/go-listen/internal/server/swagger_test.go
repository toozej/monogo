package server

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/toozej/monogo/apps/go-listen/internal/config"
	"github.com/toozej/monogo/pkg/swaggertest"
)

func newSwaggerTestServer(t *testing.T, username, password string) *Server {
	t.Helper()

	cfg := &config.Config{
		Server: config.ServerConfig{Host: "127.0.0.1", Port: 8080},
		Spotify: config.SpotifyConfig{
			ClientID:     "test_client_id",
			ClientSecret: "test_client_secret",
			RedirectURL:  "http://127.0.0.1:8080/callback",
			TokenFile:    filepath.Join(t.TempDir(), "token.json"),
		},
		Security: config.SecurityConfig{
			Username: username,
			Password: password,
			RateLimit: config.RateLimitConfig{
				RequestsPerSecond: 100,
				Burst:             100,
			},
		},
	}

	server := NewServer(cfg)
	server.setupRoutes()
	return server
}

func TestServer_ServesScalarAndDocument(t *testing.T) {
	server := newSwaggerTestServer(t, "", "")

	index := httptest.NewRecorder()
	server.router.ServeHTTP(index, httptest.NewRequest(http.MethodGet, "/swagger/index.html", http.NoBody))
	if index.Code != http.StatusOK {
		t.Fatalf("Scalar status = %d, want %d", index.Code, http.StatusOK)
	}
	if contentType := index.Header().Get("Content-Type"); !strings.Contains(contentType, "text/html") {
		t.Fatalf("Scalar Content-Type = %q, want HTML", contentType)
	}
	if !strings.Contains(index.Body.String(), "/swagger/scalar.js") {
		t.Fatal("Scalar page is missing the local script")
	}

	script := httptest.NewRecorder()
	server.router.ServeHTTP(script, httptest.NewRequest(http.MethodGet, "/swagger/scalar.js", http.NoBody))
	if script.Code != http.StatusOK {
		t.Fatalf("Scalar script status = %d, want %d", script.Code, http.StatusOK)
	}
	if contentType := script.Header().Get("Content-Type"); !strings.Contains(contentType, "text/javascript") {
		t.Fatalf("Scalar script Content-Type = %q, want JavaScript", contentType)
	}

	document := httptest.NewRecorder()
	server.router.ServeHTTP(document, httptest.NewRequest(http.MethodGet, "/swagger/doc.json", http.NoBody))
	if document.Code != http.StatusOK {
		t.Fatalf("Swagger document status = %d, want %d: %s", document.Code, http.StatusOK, document.Body.String())
	}

	swaggertest.AssertDocument(t, document.Body.Bytes(), "go-listen API",
		"/api/add-artist",
		"/api/auth-status",
		"/api/csrf-token",
		"/api/playlists",
		"/api/scrape-artists",
	)
}

func TestServer_SwaggerUsesConfiguredBasicAuth(t *testing.T) {
	server := newSwaggerTestServer(t, "docs-user", "docs-password")

	unauthorized := httptest.NewRecorder()
	server.router.ServeHTTP(unauthorized, httptest.NewRequest(http.MethodGet, "/swagger/index.html", http.NoBody))
	if unauthorized.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated Scalar status = %d, want %d", unauthorized.Code, http.StatusUnauthorized)
	}
	if challenge := unauthorized.Header().Get("WWW-Authenticate"); !strings.Contains(challenge, "Basic") {
		t.Fatalf("WWW-Authenticate = %q, want a Basic challenge", challenge)
	}

	authorized := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/swagger/index.html", http.NoBody)
	request.SetBasicAuth("docs-user", "docs-password")
	server.router.ServeHTTP(authorized, request)
	if authorized.Code != http.StatusOK {
		t.Fatalf("authenticated Scalar status = %d, want %d", authorized.Code, http.StatusOK)
	}
}
