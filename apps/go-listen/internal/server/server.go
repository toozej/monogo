package server

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	httpSwagger "github.com/swaggo/http-swagger/v2"
	_ "github.com/toozej/monogo/apps/go-listen/docs"
	"github.com/toozej/monogo/apps/go-listen/internal/config"
	"github.com/toozej/monogo/apps/go-listen/internal/middleware"
	"github.com/toozej/monogo/apps/go-listen/internal/services/playlist"
	"github.com/toozej/monogo/apps/go-listen/internal/services/scraper"
	"github.com/toozej/monogo/apps/go-listen/internal/services/spotify"
	"github.com/toozej/monogo/apps/go-listen/internal/types"
	"github.com/toozej/monogo/pkg/logging"
)

// @title go-listen API
// @version 1.0
// @description Manage Spotify incoming playlists, add artists, and discover artists by scraping web pages.
// @description When HTTP Basic Auth is configured, it protects the API and Swagger UI. POST operations also require a token from GET /api/csrf-token in the X-CSRF-Token header.
// @BasePath /
// @schemes http https
// @securityDefinitions.basic BasicAuth

//go:embed static/*
var staticFiles embed.FS

// ScraperService defines the interface for web scraping operations
type ScraperService interface {
	ScrapeArtists(url, cssSelector string) ([]string, error)
	ScrapeAndAddToPlaylist(url, cssSelector, playlistID string, force bool) (*scraper.ScrapeResult, error)
}

// Server represents the HTTP server
type Server struct {
	router             *http.ServeMux
	spotify            types.SpotifyService
	playlist           types.PlaylistManager
	scraper            ScraperService
	config             *config.Config
	logger             *slog.Logger
	rateLimiter        *middleware.RateLimiter
	securityMiddleware *middleware.SecurityMiddleware
	loggingMiddleware  *middleware.LoggingMiddleware
	server             *http.Server
}

// NewServer creates a new server instance with all components properly wired
func NewServer(cfg *config.Config) *Server {
	// Validate configuration
	if cfg == nil {
		panic("configuration cannot be nil")
	}

	// Set default logging configuration if not provided
	loggingCfg := cfg.Logging
	if loggingCfg.Level == "" {
		loggingCfg.Level = "info"
	}
	if loggingCfg.Format == "" {
		loggingCfg.Format = "json"
	}
	if loggingCfg.Output == "" {
		loggingCfg.Output = "stdout"
	}

	// Initialize structured logger (foundation component)
	logger := logging.NewLogger(logging.Config{
		Level:  loggingCfg.Level,
		Format: loggingCfg.Format,
		Output: loggingCfg.Output,
	})

	return newServerWithLogger(cfg, logger)
}

// newServerWithLogger wires a server around an already-constructed logger. It is
// separated from NewServer so tests can inject a logger that writes to a buffer;
// slog.Logger has no post-construction SetOutput, so the logger must be chosen
// before the middleware (which share it) are created.
func newServerWithLogger(cfg *config.Config, logger *slog.Logger) *Server {
	logging.WithComponent(logger, "server").Info("Initializing server components")

	// Initialize Spotify service (core business logic)
	spotifyService := spotify.NewService(cfg.Spotify, logger)

	// Initialize playlist manager (depends on Spotify service)
	playlistManager := playlist.NewService(spotifyService, logger)

	// Initialize rate limiter with default values if not configured
	requestsPerSecond := cfg.Security.RateLimit.RequestsPerSecond
	if requestsPerSecond == 0 {
		requestsPerSecond = 10 // Default to 10 requests per second
	}
	burst := cfg.Security.RateLimit.Burst
	if burst == 0 {
		burst = 20 // Default to burst of 20
	}

	// Initialize rate limiter (security component)
	rateLimiter := middleware.NewRateLimiter(requestsPerSecond, burst)

	// Initialize security middleware (depends on rate limiter)
	securityMiddleware := middleware.NewSecurityMiddleware(logger, rateLimiter, cfg.Security.TrustProxyHeaders)

	// Initialize logging middleware (depends on logger)
	loggingMiddleware := middleware.NewLoggingMiddleware(logger)

	loggingLevel := cfg.Logging.Level
	if loggingLevel == "" {
		loggingLevel = "info"
	}
	logging.WithComponent(logger, "server").Info("Server components initialized successfully",
		"spotify_configured", cfg.Spotify.ClientID != "",
		"rate_limit_rps", requestsPerSecond,
		"rate_limit_burst", burst,
		"logging_level", loggingLevel,
		"http_logging", cfg.Logging.EnableHTTP,
	)

	return &Server{
		router:             http.NewServeMux(),
		spotify:            spotifyService,
		playlist:           playlistManager,
		config:             cfg,
		logger:             logger,
		rateLimiter:        rateLimiter,
		securityMiddleware: securityMiddleware,
		loggingMiddleware:  loggingMiddleware,
	}
}

// Start starts the HTTP server
func (s *Server) Start() error {
	s.setupRoutes()

	s.server = &http.Server{
		Addr:         s.config.Server.Address(),
		Handler:      s.router,
		ReadTimeout:  time.Duration(s.config.Server.ReadTimeout) * time.Second,
		WriteTimeout: time.Duration(s.config.Server.WriteTimeout) * time.Second,
		IdleTimeout:  time.Duration(s.config.Server.IdleTimeout) * time.Second,
	}

	logging.WithComponent(s.logger, "server").Info("Starting HTTP server",
		"address", s.config.Server.Address(),
		"read_timeout", s.config.Server.ReadTimeout,
		"write_timeout", s.config.Server.WriteTimeout,
		"idle_timeout", s.config.Server.IdleTimeout,
	)
	return s.server.ListenAndServe()
}

// Stop gracefully stops the HTTP server
func (s *Server) Stop(ctx context.Context) error {
	logging.WithComponent(s.logger, "server").Info("Shutting down HTTP server")
	return s.server.Shutdown(ctx)
}

// SetScraperService sets the scraper service for the server
func (s *Server) SetScraperService(scraper ScraperService) {
	s.scraper = scraper
}

// GetSpotifyService returns the server's Spotify service for reuse by other components
func (s *Server) GetSpotifyService() types.SpotifyService {
	return s.spotify
}

// GetPlaylistManager returns the server's playlist manager for reuse by other components
func (s *Server) GetPlaylistManager() types.PlaylistManager {
	return s.playlist
}

// setupRoutes configures all HTTP routes with security and logging middleware
func (s *Server) setupRoutes() {
	// Create a new mux for routes that get the full security middleware chain,
	// including input validation and CSRF protection.
	protectedMux := http.NewServeMux()

	// Static assets are part of the same authenticated surface as the UI.
	s.setupStaticRoutes(protectedMux)

	// Web interface routes
	protectedMux.HandleFunc("/", s.handleIndex)
	protectedMux.HandleFunc("/api/csrf-token", s.handleCSRFToken)

	// API routes
	protectedMux.HandleFunc("/api/add-artist", s.handleAddArtist)
	protectedMux.HandleFunc("/api/playlists", s.handleGetPlaylists)
	protectedMux.HandleFunc("/api/auth-status", s.handleAuthStatus)
	protectedMux.HandleFunc("/api/scrape-artists", s.handleScrapeArtists)

	// Keep the interactive documentation on the same protected surface as the
	// API. When Basic Auth is configured it therefore protects both the UI and
	// its generated OpenAPI document.
	protectedMux.Handle("/swagger/", httpSwagger.Handler(
		httpSwagger.URL("/swagger/doc.json"),
	))

	// OAuth routes use GET and carry opaque, provider-issued code/state values
	// that can legitimately contain byte sequences (for example "--") which the
	// input-validation suspicious-pattern filter would reject, breaking the
	// login flow. They therefore bypass InputValidation and CSRF (which only
	// guards state-changing methods anyway) but still receive security headers,
	// rate limiting, and Basic Auth.
	authMux := http.NewServeMux()
	authMux.HandleFunc("/auth", s.handleAuth)
	authMux.HandleFunc("/callback", s.handleCallback)

	// Protected routes additionally validate user-controlled input and enforce
	// CSRF protection for state-changing methods.
	protectedHandler := s.securityMiddleware.InputValidation(
		s.securityMiddleware.CSRFProtection(protectedMux),
	)

	// Dispatch OAuth paths to the lighter chain and everything else to the
	// protected chain.
	rootMux := http.NewServeMux()
	rootMux.Handle("/", protectedHandler)
	rootMux.Handle("/auth", authMux)
	rootMux.Handle("/callback", authMux)

	// Rate limiting must wrap Basic Auth so failed password attempts cannot
	// bypass it. Security headers are outermost so they are present on rejected
	// authentication and rate-limit responses too.
	handler := s.securityMiddleware.BasicAuth(rootMux, s.config.Security.Username, s.config.Security.Password)
	handler = s.securityMiddleware.RateLimit(handler)
	handler = s.securityMiddleware.SecurityHeaders(handler)

	// Apply logging middleware (outermost layer)
	if s.config.Logging.EnableHTTP {
		handler = s.loggingMiddleware.LogRequests(handler)
	}

	// Mount the protected handler
	s.router.Handle("/", handler)
}

// setupStaticRoutes configures static file serving using embedded files.
func (s *Server) setupStaticRoutes(router *http.ServeMux) {
	staticHandler := http.FileServer(http.FS(staticFiles))
	router.Handle("/static/", staticHandler)
}

// handleCSRFToken generates and returns a CSRF token.
//
// @Summary Create a CSRF token
// @Description Returns a token for the X-CSRF-Token header required by state-changing API operations.
// @Tags security
// @Produce json
// @Success 200 {object} SwaggerCSRFTokenResponse
// @Failure 401 {string} string "Basic authentication failed"
// @Failure 429 {string} string "Rate limit exceeded"
// @Failure 500 {object} types.APIResponse
// @Security BasicAuth
// @Router /api/csrf-token [get]
func (s *Server) handleCSRFToken(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	token := s.securityMiddleware.GenerateCSRFToken()
	if token == "" {
		http.Error(w, "Failed to generate CSRF token", http.StatusInternalServerError)
		return
	}

	response := map[string]string{"csrf_token": token}
	s.writeJSONResponse(w, response, http.StatusOK)
}

// handleIndex serves the main web interface
func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// Only serve index.html for the root path
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}

	// Serve the embedded index.html file
	indexHTML, err := staticFiles.ReadFile("static/index.html")
	if err != nil {
		s.logger.ErrorContext(r.Context(), "Failed to read index.html", "component", "server", "error", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	// nosemgrep: go.lang.security.audit.xss.no-direct-write-to-responsewriter.no-direct-write-to-responsewriter
	if _, err := w.Write(indexHTML); err != nil {
		s.logger.ErrorContext(r.Context(), "Failed to write index.html response", "component", "server", "error", err)
	}
}

// handleGetPlaylists retrieves and filters playlists from the "Incoming" folder.
//
// @Summary List incoming playlists
// @Description Retrieves Spotify playlists from the Incoming folder, optionally filtered by name.
// @Tags playlists
// @Produce json
// @Param search query string false "Case-insensitive playlist name filter"
// @Success 200 {object} SwaggerPlaylistsResponse
// @Failure 401 {string} string "Basic authentication failed"
// @Failure 429 {string} string "Rate limit exceeded"
// @Failure 500 {object} types.APIResponse
// @Security BasicAuth
// @Router /api/playlists [get]
func (s *Server) handleGetPlaylists(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	s.logger.DebugContext(r.Context(), "Handling playlist retrieval request",
		"component", "server",
		"operation", "get_playlists",
	)

	// Get playlists from the playlist manager
	playlists, err := s.playlist.GetIncomingPlaylists()
	if err != nil {
		if s.handleReauthIfNeeded(w, r, err) {
			return
		}
		s.logger.ErrorContext(r.Context(), "Failed to retrieve playlists", "component", "server", "error", err)
		s.writeJSONError(w, "Failed to retrieve playlists: "+err.Error(), http.StatusInternalServerError)
		return
	}

	// Check for search filter
	searchTerm := r.URL.Query().Get("search")
	if searchTerm != "" {
		playlists = s.playlist.FilterPlaylistsBySearch(playlists, searchTerm)
		s.logger.DebugContext(r.Context(), "Filtered playlists by search term",
			"component", "server",
			"search_term", searchTerm,
			"filtered_count", len(playlists),
		)
	}

	// Generate embed URLs for each playlist (create a copy to avoid data races)
	playlistsCopy := make([]types.Playlist, len(playlists))
	for i, playlist := range playlists {
		playlistsCopy[i] = playlist
		playlistsCopy[i].EmbedURL = s.generateEmbedURL(playlist.URI)
	}

	response := types.APIResponse{
		Success: true,
		Data:    playlistsCopy,
	}

	s.writeJSONResponse(w, response, http.StatusOK)
}

// handleAddArtist handles adding an artist to a playlist with duplicate checking.
//
// @Summary Add an artist to a playlist
// @Description Adds an artist's top tracks to a Spotify playlist. Supply force=true to add tracks despite duplicate detection.
// @Tags playlists
// @Accept json
// @Produce json
// @Param X-CSRF-Token header string true "Token returned by GET /api/csrf-token"
// @Param request body types.AddArtistRequest true "Artist and target playlist"
// @Success 200 {object} SwaggerAddArtistResponse
// @Failure 400 {object} types.APIResponse
// @Failure 401 {string} string "Basic authentication failed"
// @Failure 403 {string} string "Invalid or missing CSRF token"
// @Failure 429 {string} string "Rate limit exceeded"
// @Failure 500 {object} types.APIResponse
// @Security BasicAuth
// @Router /api/add-artist [post]
func (s *Server) handleAddArtist(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req types.AddArtistRequest
	if err := s.parseJSONRequest(r, &req); err != nil {
		s.logger.WarnContext(r.Context(), "Invalid JSON request", "component", "server", "error", err)
		s.writeJSONError(w, "Invalid request format", http.StatusBadRequest)
		return
	}

	// Validate request
	if err := s.validateAddArtistRequest(&req); err != nil {
		s.logger.WarnContext(r.Context(), "Invalid add artist request",
			"error", err,
			"component", "server",
			"artist_name", req.ArtistName,
			"playlist_id", req.PlaylistID,
		)
		s.writeJSONError(w, err.Error(), http.StatusBadRequest)
		return
	}

	s.logger.InfoContext(r.Context(), "Processing add artist request",
		"component", "server",
		"artist_name", req.ArtistName,
		"playlist_id", req.PlaylistID,
		"force", req.Force,
	)

	// Add artist to playlist
	result, err := s.playlist.AddArtistToPlaylist(req.ArtistName, req.PlaylistID, req.Force)
	if err != nil {
		if s.handleReauthIfNeeded(w, r, err) {
			return
		}
		s.logger.ErrorContext(r.Context(), "Failed to add artist to playlist", "component", "server", "error", err)
		s.writeJSONError(w, "Failed to add artist: "+err.Error(), http.StatusInternalServerError)
		return
	}

	// Create appropriate response based on result
	switch {
	case result.Success:
		response := types.WebUIResponse{
			Success: true,
			Message: result.Message,
			Data:    result,
		}
		s.writeJSONResponse(w, response, http.StatusOK)
	case result.WasDuplicate:
		response := types.WebUIResponse{
			Success:     false,
			Message:     result.Message,
			IsDuplicate: true,
			Data:        result,
		}
		s.writeJSONResponse(w, response, http.StatusOK)
	default:
		s.writeJSONError(w, result.Message, http.StatusBadRequest)
	}
}

// handleScrapeArtists handles scraping artists from a URL and adding them to a playlist.
//
// @Summary Scrape and add artists
// @Description Extracts artist names from a web page, matches them against Spotify, and adds their top tracks to a playlist.
// @Tags scraping
// @Accept json
// @Produce json
// @Param X-CSRF-Token header string true "Token returned by GET /api/csrf-token"
// @Param request body types.ScrapeArtistsRequest true "Source page and target playlist"
// @Success 200 {object} SwaggerScrapeArtistsResponse
// @Failure 400 {object} types.APIResponse
// @Failure 401 {string} string "Basic authentication failed"
// @Failure 403 {string} string "Invalid or missing CSRF token"
// @Failure 429 {string} string "Rate limit exceeded"
// @Failure 500 {object} types.APIResponse
// @Failure 503 {object} types.APIResponse "Scraper service is unavailable"
// @Security BasicAuth
// @Router /api/scrape-artists [post]
func (s *Server) handleScrapeArtists(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// Check if scraper service is available
	if s.scraper == nil {
		s.logger.ErrorContext(r.Context(), "Scraper service not initialized", "component", "server")
		s.writeJSONError(w, "Scraper service not available", http.StatusServiceUnavailable)
		return
	}

	var req types.ScrapeArtistsRequest
	if err := s.parseJSONRequest(r, &req); err != nil {
		s.logger.WarnContext(r.Context(), "Invalid JSON request", "component", "server", "error", err)
		s.writeJSONError(w, "Invalid request format", http.StatusBadRequest)
		return
	}

	// Validate request
	if err := s.validateScrapeArtistsRequest(&req); err != nil {
		s.logger.WarnContext(r.Context(), "Invalid scrape artists request",
			"error", err,
			"component", "server",
			"url", req.URL,
			"css_selector", req.CSSSelector,
			"playlist_id", req.PlaylistID,
		)
		s.writeJSONError(w, err.Error(), http.StatusBadRequest)
		return
	}

	s.logger.InfoContext(r.Context(), "Processing scrape artists request",
		"component", "server",
		"url", req.URL,
		"css_selector", req.CSSSelector,
		"playlist_id", req.PlaylistID,
		"force", req.Force,
	)

	// Perform scraping operation
	result, err := s.scraper.ScrapeAndAddToPlaylist(req.URL, req.CSSSelector, req.PlaylistID, req.Force)
	if err != nil {
		if s.handleReauthIfNeeded(w, r, err) {
			return
		}
		s.logger.ErrorContext(r.Context(), "Failed to scrape artists", "component", "server", "error", err)
		s.writeJSONError(w, "Failed to scrape artists: "+err.Error(), http.StatusInternalServerError)
		return
	}

	// Return successful response
	response := types.ScrapeArtistsResponse{
		Success: true,
		Data:    result,
	}

	s.writeJSONResponse(w, response, http.StatusOK)
}

// Helper methods

// parseJSONRequest parses JSON request body into the provided struct
func (s *Server) parseJSONRequest(r *http.Request, v interface{}) error {
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	return decoder.Decode(v)
}

// validateAddArtistRequest validates the add artist request
func (s *Server) validateAddArtistRequest(req *types.AddArtistRequest) error {
	if strings.TrimSpace(req.ArtistName) == "" {
		return fmt.Errorf("artist name is required")
	}
	if len(req.ArtistName) > 100 {
		return fmt.Errorf("artist name too long (max 100 characters)")
	}
	if strings.TrimSpace(req.PlaylistID) == "" {
		return fmt.Errorf("playlist ID is required")
	}
	return nil
}

// validateScrapeArtistsRequest validates the scrape artists request
func (s *Server) validateScrapeArtistsRequest(req *types.ScrapeArtistsRequest) error {
	// Validate URL
	if strings.TrimSpace(req.URL) == "" {
		return fmt.Errorf("URL is required")
	}

	// Basic URL validation - check for http/https scheme
	if !strings.HasPrefix(req.URL, "http://") && !strings.HasPrefix(req.URL, "https://") {
		return fmt.Errorf("URL must start with http:// or https://")
	}

	// Validate CSS selector length
	if len(req.CSSSelector) > 500 {
		return fmt.Errorf("CSS selector too long (max 500 characters)")
	}

	// Validate playlist ID
	if strings.TrimSpace(req.PlaylistID) == "" {
		return fmt.Errorf("playlist ID is required")
	}

	return nil
}

// generateEmbedURL generates a Spotify embed URL from a playlist URI
func (s *Server) generateEmbedURL(playlistURI string) string {
	// Convert spotify:playlist:ID to https://open.spotify.com/embed/playlist/ID
	if strings.HasPrefix(playlistURI, "spotify:playlist:") {
		playlistID := strings.TrimPrefix(playlistURI, "spotify:playlist:")
		// Add theme parameter for better embedding experience
		return fmt.Sprintf("https://open.spotify.com/embed/playlist/%s?utm_source=generator&theme=0", playlistID)
	}
	return ""
}

// handleReauthIfNeeded reports whether err indicates the Spotify refresh
// token is no longer valid and, if so, writes a 401 response instructing the
// client to reauthenticate. Per Spotify's refresh token guidance, when a
// refresh fails with invalid_grant the app must redirect the user to sign in
// again rather than retrying. Returns true when the error was handled.
func (s *Server) handleReauthIfNeeded(w http.ResponseWriter, r *http.Request, err error) bool {
	if !errors.Is(err, types.ErrReauthenticationRequired) {
		return false
	}
	s.logger.WarnContext(r.Context(), "Spotify reauthorization required; client must sign in again", "component", "server", "error", err)
	authURL := s.spotify.GetAuthURL()
	response := types.APIResponse{
		Success: false,
		Error:   "Spotify reauthorization required",
		Data: map[string]any{
			"reauth_required": true,
			"auth_url":        authURL,
		},
	}
	s.writeJSONResponse(w, response, http.StatusUnauthorized)
	return true
}

// writeJSONResponse writes a JSON response
func (s *Server) writeJSONResponse(w http.ResponseWriter, data interface{}, statusCode int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)

	if err := json.NewEncoder(w).Encode(data); err != nil {
		s.logger.Error("Failed to encode JSON response", "component", "server", "error", err)
	}
}

// writeJSONError writes a JSON error response
func (s *Server) writeJSONError(w http.ResponseWriter, message string, statusCode int) {
	response := types.APIResponse{
		Success: false,
		Error:   message,
	}
	s.writeJSONResponse(w, response, statusCode)
}

// handleAuth redirects to Spotify authorization
func (s *Server) handleAuth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	authURL := s.spotify.GetAuthURL()
	if authURL == "" {
		http.Error(w, "Authentication not available", http.StatusInternalServerError)
		return
	}

	s.logger.InfoContext(r.Context(), "Redirecting to Spotify authentication",
		"component", "server",
		"operation", "auth_redirect",
	)

	http.Redirect(w, r, authURL, http.StatusTemporaryRedirect)
}

// handleCallback handles the OAuth callback from Spotify
func (s *Server) handleCallback(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	code := r.URL.Query().Get("code")
	state := r.URL.Query().Get("state")
	errorParam := r.URL.Query().Get("error")

	if errorParam != "" {
		s.logger.ErrorContext(r.Context(), "Spotify authentication error",
			"component", "server",
			"operation", "auth_callback",
			"error", errorParam,
		)
		http.Error(w, "Authentication failed: "+errorParam, http.StatusBadRequest)
		return
	}

	if code == "" || state == "" {
		s.logger.ErrorContext(r.Context(), "Missing code or state in callback", "component", "server")
		http.Error(w, "Invalid callback parameters", http.StatusBadRequest)
		return
	}

	s.logger.InfoContext(r.Context(), "Processing Spotify authentication callback",
		"component", "server",
		"operation", "auth_callback",
	)

	err := s.spotify.CompleteAuth(code, state)
	if err != nil {
		s.logger.ErrorContext(r.Context(), "Failed to complete authentication", "component", "server", "error", err)
		if errors.Is(err, spotify.ErrInvalidOAuthState) {
			http.Error(w, "Invalid callback state", http.StatusBadRequest)
			return
		}
		http.Error(w, "Authentication failed", http.StatusInternalServerError)
		return
	}

	s.logger.InfoContext(r.Context(), "Spotify authentication completed successfully", "component", "server")

	// Redirect to main page with success message
	w.Header().Set("Content-Type", "text/html")
	w.WriteHeader(http.StatusOK)
	if _, err := w.Write([]byte(`
		<!DOCTYPE html>
		<html>
		<head>
			<title>Authentication Successful</title>
			<style>
				body { font-family: Arial, sans-serif; text-align: center; margin-top: 50px; }
				.success { color: green; }
				.button { background-color: #1db954; color: white; padding: 10px 20px; text-decoration: none; border-radius: 5px; }
			</style>
		</head>
		<body>
			<h1 class="success">✓ Authentication Successful!</h1>
			<p>You have successfully authenticated with Spotify.</p>
			<a href="/" class="button">Go to Application</a>
		</body>
		</html>
	`)); err != nil {
		s.logger.ErrorContext(r.Context(), "Failed to write authentication success response", "component", "server", "error", err)
	}
}

// handleAuthStatus returns the current Spotify authentication status.
//
// @Summary Get Spotify authentication status
// @Description Reports whether the server has an authenticated Spotify session and, when needed, returns the Spotify authorization URL.
// @Tags authentication
// @Produce json
// @Success 200 {object} SwaggerAuthStatusResponse
// @Failure 401 {string} string "Basic authentication failed"
// @Failure 429 {string} string "Rate limit exceeded"
// @Security BasicAuth
// @Router /api/auth-status [get]
func (s *Server) handleAuthStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	isAuthenticated := s.spotify.IsAuthenticated()
	authURL := ""
	if !isAuthenticated {
		authURL = s.spotify.GetAuthURL()
	}

	response := types.APIResponse{
		Success: true,
		Data: map[string]any{
			"authenticated": isAuthenticated,
			"auth_url":      authURL,
		},
	}

	s.writeJSONResponse(w, response, http.StatusOK)
}
