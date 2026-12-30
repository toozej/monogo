package web

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"log/slog"

	"github.com/toozej/monogo/apps/RSSFFS/internal/RSSFFS"
)

// SubmitRequest represents the form submission data
type SubmitRequest struct {
	URL           string `json:"url"`
	Category      string `json:"category"`
	SingleURLMode bool   `json:"single_url_mode"`
}

// SubmitResponse represents the JSON response sent back to the client
type SubmitResponse struct {
	Success          bool              `json:"success"`
	Message          string            `json:"message"`
	Count            int               `json:"count,omitempty"`
	Error            string            `json:"error,omitempty"`
	ValidationErrors []ValidationError `json:"validation_errors,omitempty"`
}

// CategoryResponse represents the JSON response for category list
type CategoryResponse struct {
	Success    bool                   `json:"success"`
	Categories []CategoryResponseItem `json:"categories,omitempty"`
	Error      string                 `json:"error,omitempty"`
}

// CategoryResponseItem represents a single category in the response
type CategoryResponseItem struct {
	ID    int    `json:"id"`
	Title string `json:"title"`
}

// ValidationError represents a validation error with field-specific details
type ValidationError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

// ValidationErrors represents multiple validation errors
type ValidationErrors struct {
	Errors []ValidationError `json:"errors"`
}

const submissionTimeout = 2 * time.Minute

func (ve ValidationErrors) Error() string {
	if len(ve.Errors) == 0 {
		return "validation failed"
	}
	return ve.Errors[0].Message
}

// handleSubmit processes form submissions and integrates with RSSFFS core.
//
// @Summary Discover and subscribe to RSS feeds
// @Description Finds RSS feeds from the submitted URL and subscribes to them through the configured RSS reader. X-CSRF-Token must match the csrf_token cookie issued by GET /. Basic authentication is required when web credentials are configured.
// @Tags feeds
// @Accept x-www-form-urlencoded
// @Produce json
// @Param url formData string true "Page URL to inspect" format(uri)
// @Param category formData string false "RSS reader category for subscribed feeds" maxlength(100)
// @Param single_url_mode formData boolean false "Only search the submitted URL's domain" default(false)
// @Param X-CSRF-Token header string true "CSRF token matching the csrf_token cookie"
// @Security BasicAuth
// @Success 200 {object} SubmitResponse
// @Failure 400 {object} SubmitResponse
// @Failure 401 {string} string "Unauthorized"
// @Failure 403 {object} SubmitResponse
// @Failure 429 {string} string "Rate limit exceeded"
// @Failure 500 {object} SubmitResponse
// @Router /submit [post]
func (s *Server) handleSubmit(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// Set response content type
	w.Header().Set("Content-Type", "application/json")

	// Parse form data with size limit
	r.Body = http.MaxBytesReader(w, r.Body, 1024*1024) // 1MB limit
	if err := r.ParseForm(); err != nil {
		s.sendErrorResponse(w, "Invalid form data", "Request too large or malformed", http.StatusBadRequest)
		return
	}

	// Validate CSRF token using double submit cookie method
	csrfCookie, err := r.Cookie("csrf_token")
	if err != nil {
		slog.Warn(fmt.Sprintf("CSRF cookie not found: %v", err))
		s.sendErrorResponse(w, "Invalid security token", "Please refresh the page and try again", http.StatusForbidden)
		return
	}

	csrfHeader := r.Header.Get("X-CSRF-Token")
	if csrfHeader == "" || csrfHeader != csrfCookie.Value {
		slog.Warn("Invalid CSRF token", "client_ip", getClientIP(r))
		s.sendErrorResponse(w, "Invalid security token", "Please refresh the page and try again", http.StatusForbidden)
		return
	}

	// Extract and sanitize form values
	rawURL := r.FormValue("url")
	rawCategory := r.FormValue("category")
	rawSingleURLMode := r.FormValue("single_url_mode")

	req := SubmitRequest{
		URL:           s.sanitizeInput(strings.TrimSpace(rawURL)),
		Category:      s.sanitizeInput(strings.TrimSpace(rawCategory)),
		SingleURLMode: rawSingleURLMode == "true",
	}

	// Validate input
	if validationErr := s.validateSubmission(req); validationErr != nil {
		s.sendValidationErrorResponse(w, *validationErr)
		return
	}

	// Process the submission
	ctx, cancel := context.WithTimeout(r.Context(), submissionTimeout)
	defer cancel()
	response := s.processSubmissionContext(ctx, req)

	// Send JSON response
	w.WriteHeader(s.getStatusCode(response))
	if err := json.NewEncoder(w).Encode(response); err != nil {
		slog.Error(fmt.Sprintf("Error encoding JSON response: %v", err))
	}
}

// sanitizeInput removes transport-hostile bytes without HTML-escaping semantic
// values. Rendering layers are responsible for context-appropriate escaping.
func (s *Server) sanitizeInput(input string) string {
	return strings.TrimSpace(strings.ReplaceAll(input, "\x00", ""))
}

// validateSubmission validates form input data comprehensively
func (s *Server) validateSubmission(req SubmitRequest) *ValidationErrors {
	var errors []ValidationError

	// Validate URL
	if urlErr := s.validateURL(req.URL); urlErr != nil {
		errors = append(errors, ValidationError{
			Field:   "url",
			Message: urlErr.Error(),
		})
	}

	// Validate category
	if categoryErr := s.validateCategory(req.Category); categoryErr != nil {
		errors = append(errors, ValidationError{
			Field:   "category",
			Message: categoryErr.Error(),
		})
	}

	if len(errors) > 0 {
		return &ValidationErrors{Errors: errors}
	}

	return nil
}

// validateURL validates URL format and constraints
func (s *Server) validateURL(urlStr string) error {
	// Check if URL is provided
	if urlStr == "" {
		return fmt.Errorf("URL is required")
	}

	// Check URL length
	if len(urlStr) > 2048 {
		return fmt.Errorf("URL is too long (maximum 2048 characters)")
	}

	// Check for valid UTF-8
	if !utf8.ValidString(urlStr) {
		return fmt.Errorf("URL contains invalid characters")
	}

	// Parse and validate URL format
	parsedURL, err := url.Parse(urlStr)
	if err != nil {
		return fmt.Errorf("invalid URL format")
	}

	// Ensure URL has a scheme
	if parsedURL.Scheme == "" {
		return fmt.Errorf("URL must include protocol (http:// or https://)")
	}

	// Validate scheme
	if parsedURL.Scheme != "http" && parsedURL.Scheme != "https" {
		return fmt.Errorf("URL must use http or https protocol")
	}

	// Ensure URL has a host
	if parsedURL.Host == "" {
		return fmt.Errorf("URL must include a valid domain")
	}

	// Validate host format
	if len(parsedURL.Host) > 253 {
		return fmt.Errorf("domain name is too long")
	}

	// Check for suspicious patterns
	suspiciousPatterns := []string{
		"javascript:", "data:", "vbscript:", "file:", "ftp:",
	}
	lowerURL := strings.ToLower(urlStr)
	for _, pattern := range suspiciousPatterns {
		if strings.Contains(lowerURL, pattern) {
			return fmt.Errorf("URL contains potentially unsafe protocol")
		}
	}

	hostname := strings.TrimSuffix(strings.ToLower(parsedURL.Hostname()), ".")
	if hostname == "localhost" || strings.HasSuffix(hostname, ".localhost") {
		return fmt.Errorf("local URLs are not allowed")
	}
	if ip := net.ParseIP(hostname); ip != nil && (!ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast()) {
		return fmt.Errorf("local URLs are not allowed")
	}

	return nil
}

// validateCategory validates category format and constraints
func (s *Server) validateCategory(category string) error {
	// Category is optional
	if category == "" {
		return nil
	}

	// Check length
	if len(category) > 100 {
		return fmt.Errorf("category name must be 100 characters or less")
	}

	// Check for valid UTF-8
	if !utf8.ValidString(category) {
		return fmt.Errorf("category contains invalid characters")
	}

	// Allow alphanumeric, spaces, hyphens, underscores, and common punctuation
	validCategory := regexp.MustCompile(`^[a-zA-Z0-9 _.,!?()-]+$`)
	if !validCategory.MatchString(category) {
		return fmt.Errorf("category name contains invalid characters (only letters, numbers, spaces, and basic punctuation allowed)")
	}

	// Check for suspicious patterns
	suspiciousPatterns := []string{
		"<script", "</script", "javascript:", "onclick", "onerror", "onload",
	}
	lowerCategory := strings.ToLower(category)
	for _, pattern := range suspiciousPatterns {
		if strings.Contains(lowerCategory, pattern) {
			return fmt.Errorf("category contains potentially unsafe content")
		}
	}

	return nil
}

// processSubmission processes the validated form submission using RSSFFS core
func (s *Server) processSubmission(req SubmitRequest) SubmitResponse {
	return s.processSubmissionContext(context.Background(), req)
}

func (s *Server) processSubmissionContext(ctx context.Context, req SubmitRequest) SubmitResponse {
	if s.debug {
		slog.Debug(fmt.Sprintf("Processing submission: URL=%s, Category=%s, SingleURLMode=%t", req.URL, req.Category, req.SingleURLMode))
	}

	// Check if we're in a test environment (test endpoints)
	if strings.Contains(s.config.RSSReaderEndpoint, "test.example.com") {
		return s.processTestSubmission(req)
	}

	// Call the RSSFFS core function
	count, err := RSSFFS.RunContext(ctx, req.URL, req.Category, s.debug, false, req.SingleURLMode || s.config.SingleURLMode, s.config)
	if err != nil {
		slog.Error(fmt.Sprintf("Error processing RSSFFS request: %v", err))
		return SubmitResponse{
			Success: false,
			Error:   "Processing Error",
			Message: "An internal error occurred while processing your request.",
		}
	}

	// Formulate a success message
	var successMessage string
	if count > 0 {
		successMessage = fmt.Sprintf("Successfully found and subscribed to %d feed(s).", count)
	} else {
		successMessage = "Processing complete. No new RSS feeds were subscribed."
	}

	return SubmitResponse{
		Success: true,
		Message: successMessage,
		Count:   count,
	}
}

// processTestSubmission handles submissions in test mode
func (s *Server) processTestSubmission(req SubmitRequest) SubmitResponse {
	// Generate mode-specific messages for test responses
	var modePrefix string
	if req.SingleURLMode {
		domain := s.extractDomainFromURL(req.URL)
		if domain == req.URL {
			modePrefix = "Single URL mode (domain extraction failed) - "
		} else {
			modePrefix = fmt.Sprintf("Single URL mode (checking %s only) - ", domain)
		}
	} else {
		modePrefix = "Traversal mode - "
	}

	// Simulate different responses based on URL for testing
	switch req.URL {
	case "https://test-success.example.com":
		return SubmitResponse{
			Success: true,
			Message: modePrefix + "successfully found and subscribed to 2 RSS feeds",
			Count:   2,
		}
	case "https://test-no-feeds.example.com":
		var message string
		if req.SingleURLMode {
			message = modePrefix + "no RSS feeds found on the target domain (checked common patterns: /index.xml, /feed, /rss, /atom.xml)"
		} else {
			message = modePrefix + "no RSS feeds found across all discovered domains"
		}
		return SubmitResponse{
			Success: true,
			Message: message,
			Count:   0,
		}
	case "https://test-error.example.com":
		var errorMessage string
		if req.SingleURLMode {
			errorMessage = "Single URL mode: Unable to connect to the target domain"
		} else {
			errorMessage = "Traversal mode: Unable to connect to the provided URL"
		}
		return SubmitResponse{
			Success: false,
			Error:   "Network Error",
			Message: errorMessage,
		}
	default:
		// For any other URL in test mode, return a generic test response
		return SubmitResponse{
			Success: false,
			Error:   "Test Environment",
			Message: "RSS reader API endpoint is not configured for production use",
		}
	}
}

// sendErrorResponse sends a standardized error response
func (s *Server) sendErrorResponse(w http.ResponseWriter, error, message string, statusCode int) {
	response := SubmitResponse{
		Success: false,
		Error:   error,
		Message: message,
	}

	w.WriteHeader(statusCode)
	if err := json.NewEncoder(w).Encode(response); err != nil {
		slog.Error(fmt.Sprintf("Error encoding error response: %v", err))
	}
}

// sendValidationErrorResponse sends a detailed validation error response
func (s *Server) sendValidationErrorResponse(w http.ResponseWriter, validationErrors ValidationErrors) {
	// Create a user-friendly message
	message := "Please correct the following errors:"
	if len(validationErrors.Errors) == 1 {
		message = validationErrors.Errors[0].Message
	}

	response := SubmitResponse{
		Success:          false,
		Error:            "Validation Error",
		Message:          message,
		ValidationErrors: validationErrors.Errors,
	}

	w.WriteHeader(http.StatusBadRequest)
	if err := json.NewEncoder(w).Encode(response); err != nil {
		slog.Error(fmt.Sprintf("Error encoding validation error response: %v", err))
	}
}

// handleCategories fetches available categories from the RSS reader.
//
// @Summary List RSS reader categories
// @Description Returns categories from the configured RSS reader. If it cannot be reached, the response contains a fallback category list with ID 0. Basic authentication is required when web credentials are configured.
// @Tags categories
// @Produce json
// @Security BasicAuth
// @Success 200 {object} CategoryResponse
// @Failure 401 {string} string "Unauthorized"
// @Router /categories [get]
func (s *Server) handleCategories(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// Set response content type
	w.Header().Set("Content-Type", "application/json")

	// Check if we're in a test environment
	if strings.Contains(s.config.RSSReaderEndpoint, "test.example.com") {
		s.sendTestCategoriesResponse(w)
		return
	}

	// Fetch categories from RSS reader API
	categories, err := s.fetchCategoriesFromAPI(r.Context())
	if err != nil {
		slog.Warn(fmt.Sprintf("Could not fetch categories from RSS reader: %v", err))
		// Instead of returning an error, provide a fallback with common categories
		s.sendFallbackCategoriesResponse(w)
		return
	}

	// Send successful response
	response := CategoryResponse{
		Success:    true,
		Categories: categories,
	}

	w.WriteHeader(http.StatusOK)
	if err := json.NewEncoder(w).Encode(response); err != nil {
		slog.Error(fmt.Sprintf("Error encoding categories response: %v", err))
	}
}

// fetchCategoriesFromAPI fetches categories from the RSS reader API
func (s *Server) fetchCategoriesFromAPI(ctx context.Context) ([]CategoryResponseItem, error) {
	// Create HTTP request to fetch categories
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("%s/v1/categories", s.config.RSSReaderEndpoint), nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	req.Header.Set("X-Auth-Token", s.config.RSSReaderAPIKey)
	req.Header.Set("Content-Type", "application/json")

	client := &http.Client{
		Timeout: 10 * time.Second,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	resp, err := client.Do(req) // #nosec G704 -- URL is from config, not user input
	if err != nil {
		return nil, fmt.Errorf("failed to fetch categories: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("API returned status code: %d", resp.StatusCode)
	}

	// Parse the JSON response using the existing Category struct from RSSFFS package
	var apiCategories []RSSFFS.Category
	if err := json.NewDecoder(resp.Body).Decode(&apiCategories); err != nil {
		return nil, fmt.Errorf("failed to decode response: %w", err)
	}

	// Convert to response format
	categories := make([]CategoryResponseItem, len(apiCategories))
	for i, cat := range apiCategories {
		categories[i] = CategoryResponseItem{
			ID:    cat.ID,
			Title: cat.Title,
		}
	}

	return categories, nil
}

// sendTestCategoriesResponse sends a test response for categories
func (s *Server) sendTestCategoriesResponse(w http.ResponseWriter) {
	response := CategoryResponse{
		Success: true,
		Categories: []CategoryResponseItem{
			{ID: 1, Title: "News"},
			{ID: 2, Title: "Technology"},
			{ID: 3, Title: "Science"},
			{ID: 4, Title: "Entertainment"},
			{ID: 5, Title: "Sports"},
		},
	}

	w.WriteHeader(http.StatusOK)
	if err := json.NewEncoder(w).Encode(response); err != nil {
		slog.Error(fmt.Sprintf("Error encoding test categories response: %v", err))
	}
}

// sendFallbackCategoriesResponse sends a fallback response when RSS reader is not accessible
func (s *Server) sendFallbackCategoriesResponse(w http.ResponseWriter) {
	response := CategoryResponse{
		Success: true,
		Categories: []CategoryResponseItem{
			{ID: 0, Title: "General"},
			{ID: 0, Title: "News"},
			{ID: 0, Title: "Technology"},
			{ID: 0, Title: "Science"},
			{ID: 0, Title: "Business"},
			{ID: 0, Title: "Entertainment"},
			{ID: 0, Title: "Sports"},
			{ID: 0, Title: "Health"},
			{ID: 0, Title: "Politics"},
			{ID: 0, Title: "Education"},
			{ID: 0, Title: "Travel"},
			{ID: 0, Title: "Food"},
			{ID: 0, Title: "Lifestyle"},
			{ID: 0, Title: "Gaming"},
			{ID: 0, Title: "Finance"},
		},
	}

	w.WriteHeader(http.StatusOK)
	if err := json.NewEncoder(w).Encode(response); err != nil {
		slog.Error(fmt.Sprintf("Error encoding fallback categories response: %v", err))
	}
}

// sendCategoriesErrorResponse sends an error response for categories
func (s *Server) sendCategoriesErrorResponse(w http.ResponseWriter, error, message string) {
	response := CategoryResponse{
		Success: false,
		Error:   error,
	}

	w.WriteHeader(http.StatusInternalServerError)
	if err := json.NewEncoder(w).Encode(response); err != nil {
		slog.Error(fmt.Sprintf("Error encoding categories error response: %v", err))
	}
}

// extractDomainFromURL extracts the domain from a URL for display purposes
func (s *Server) extractDomainFromURL(urlStr string) string {
	parsedURL, err := url.Parse(urlStr)
	if err != nil {
		return urlStr // Return original URL if parsing fails
	}
	hostname := parsedURL.Hostname()
	if hostname == "" {
		return urlStr // Return original URL if no hostname found
	}
	return hostname
}

// getStatusCode returns appropriate HTTP status code based on response
func (s *Server) getStatusCode(response SubmitResponse) int {
	if response.Success {
		return http.StatusOK
	}
	return http.StatusInternalServerError
}
