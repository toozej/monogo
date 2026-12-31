// Package scalar serves the API reference and its local assets.
package scalar

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"io"
	"net/http"
)

// @scalar/api-reference 1.89.0, dist/browser/standalone.js compressed with gzip -n -9.
//
//go:embed scalar.js.gz
var bundle []byte

const index = `<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>API Reference</title>
  <link rel="icon" href="data:,">
</head>
<body>
  <div id="app"></div>
  <script src="/swagger/scalar.js"></script>
  <script src="/swagger/config.js"></script>
</body>
</html>`

const config = `Scalar.createApiReference('#app', {
  url: '/swagger/doc.json',
  agent: { disabled: true },
  telemetry: false,
  withDefaultFonts: false,
  showDeveloperTools: 'never',
})`

// Handler serves a generated Swagger document under the app's /swagger/ route.
func Handler(document string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /swagger/{$}", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/swagger/index.html", http.StatusFound)
	})
	mux.HandleFunc("GET /swagger/index.html", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; font-src 'self' data:; connect-src 'self'; worker-src 'self' blob:; form-action 'self'; frame-ancestors 'none'; base-uri 'self'")
		_, _ = io.WriteString(w, index)
	})
	mux.HandleFunc("GET /swagger/config.js", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/javascript")
		_, _ = io.WriteString(w, config)
	})
	mux.HandleFunc("GET /swagger/scalar.js", func(w http.ResponseWriter, _ *http.Request) {
		js, err := gzip.NewReader(bytes.NewReader(bundle))
		if err != nil {
			http.Error(w, "Cannot load Scalar", http.StatusInternalServerError)
			return
		}
		defer func() { _ = js.Close() }()
		w.Header().Set("Content-Type", "text/javascript")
		_, _ = io.CopyN(w, js, 8<<20)
	})
	mux.HandleFunc("GET /swagger/doc.json", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(document))
	})
	return mux
}
