package scalar

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLocalReference(t *testing.T) {
	handler := Handler("{}")
	page := httptest.NewRecorder()
	handler.ServeHTTP(page, httptest.NewRequest(http.MethodGet, "/swagger/index.html", http.NoBody))
	if !strings.Contains(page.Header().Get("Content-Security-Policy"), "connect-src 'self';") {
		t.Error("the API reference must restrict connections to the app origin")
	}
	if !strings.Contains(page.Body.String(), "/swagger/config.js") {
		t.Fatal("the API reference is missing the local configuration")
	}

	script := httptest.NewRecorder()
	handler.ServeHTTP(script, httptest.NewRequest(http.MethodGet, "/swagger/config.js", http.NoBody))
	for _, setting := range []string{"url: '/swagger/doc.json'", "agent: { disabled: true }", "telemetry: false", "withDefaultFonts: false", "showDeveloperTools: 'never'"} {
		if !strings.Contains(script.Body.String(), setting) {
			t.Errorf("missing Scalar setting %q", setting)
		}
	}
}
