package RSSFFS

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"golang.org/x/time/rate"

	"log/slog"
)

type Feed struct {
	ID int `json:"id"`
	// Other fields in the feed struct can be added as needed
}

var limiter = rate.NewLimiter(1, 5) // Allow 1 request per second with a burst size of 1
var readerHTTPClient = &http.Client{
	Timeout: 15 * time.Second,
	CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
		// Reader API requests carry a custom authentication header. Never follow
		// redirects, which could forward that secret to another origin.
		return http.ErrUseLastResponse
	},
}

func getCategoryId(ctx context.Context, apiEndpoint, apiKey, category string) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf(`%s/v1/categories`, apiEndpoint), nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("X-Auth-Token", apiKey)
	req.Header.Set("Content-Type", "application/json")

	resp, err := readerHTTPClient.Do(req) // #nosec G704 -- apiEndpoint is from config, not user input
	if err != nil {
		return 0, err
	}
	defer func() {
		if err := resp.Body.Close(); err != nil {
			slog.Error(fmt.Sprintf("Error closing response body: %v", err))
		}
	}()

	// Check for a successful response
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("failed to fetch categories, status code: %d", resp.StatusCode)
	}

	// Parse the JSON response
	var categories []Category
	if err := json.NewDecoder(resp.Body).Decode(&categories); err != nil {
		return 0, err
	}

	// Search for the category by title (case insensitive)
	for _, cat := range categories {
		if strings.EqualFold(cat.Title, category) {
			slog.Debug(fmt.Sprintf("Found RSS reader category %s which has ID %d\n", category, cat.ID))
			return cat.ID, nil
		}
	}

	// Return 0 if the category is not found
	return 0, nil
}

func subscribeToFeed(ctx context.Context, apiEndpoint string, apiKey string, categoryId int, rssFeed string) error {
	// Wait for permission to proceed from the rate limiter
	err := limiter.Wait(ctx)
	if err != nil {
		return err
	}

	body, err := json.Marshal(map[string]any{"feed_url": rssFeed, "category_id": categoryId})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, fmt.Sprintf(`%s/v1/feeds`, apiEndpoint), bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("X-Auth-Token", apiKey)
	req.Header.Set("Content-Type", "application/json")

	resp, err := readerHTTPClient.Do(req) // #nosec G704 -- apiEndpoint/rssFeed are from config
	if err != nil {
		return err
	}
	defer func() {
		if err := resp.Body.Close(); err != nil {
			slog.Error(fmt.Sprintf("Error closing response body: %v", err))
		}
	}()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		slog.Debug(fmt.Sprintf("Got response %s with response code %d\n", resp.Status, resp.StatusCode))
		return fmt.Errorf("failed to subscribe, status code: %d", resp.StatusCode)
	}

	slog.Info(fmt.Sprint("Subscribed to RSS feed: ", rssFeed))
	return nil
}

func getCategoryFeeds(ctx context.Context, apiEndpoint string, apiKey string, categoryId int) ([]int, error) {
	url := fmt.Sprintf("%s/v1/categories/%d/feeds", apiEndpoint, categoryId)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-Auth-Token", apiKey)
	req.Header.Set("Content-Type", "application/json")

	resp, err := readerHTTPClient.Do(req) // #nosec G704 -- apiEndpoint is from config
	if err != nil {
		return nil, err
	}
	defer func() {
		if err := resp.Body.Close(); err != nil {
			slog.Error(fmt.Sprintf("Error closing response body: %v", err))
		}
	}()
	if resp.StatusCode != http.StatusOK {
		slog.Debug(fmt.Sprintf("Received unexpected status code %d when fetching feeds for category %d", resp.StatusCode, categoryId))
		return nil, fmt.Errorf("failed to fetch feeds, status code: %d", resp.StatusCode)
	}

	// Parse the response body
	var feeds []Feed
	if err := json.NewDecoder(resp.Body).Decode(&feeds); err != nil {
		return nil, err
	}

	// Extract the feed IDs from the feeds
	var feedIDs []int
	for _, feed := range feeds {
		feedIDs = append(feedIDs, feed.ID)
	}

	slog.Info(fmt.Sprintf("Found %d feeds for category ID %d", len(feedIDs), categoryId))
	return feedIDs, nil
}

func deleteFeed(ctx context.Context, apiEndpoint string, apiKey string, feedId int) error {
	// Wait for permission to proceed from the rate limiter
	err := limiter.Wait(ctx)
	if err != nil {
		return err
	}

	// Construct the URL for the DELETE request
	url := fmt.Sprintf("%s/v1/feeds/%d", apiEndpoint, feedId)

	// Create a new DELETE request
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("X-Auth-Token", apiKey)
	req.Header.Set("Content-Type", "application/json")

	resp, err := readerHTTPClient.Do(req) // #nosec G704 -- apiEndpoint is from config
	if err != nil {
		return err
	}
	defer func() {
		if err := resp.Body.Close(); err != nil {
			slog.Error(fmt.Sprintf("Error closing response body: %v", err))
		}
	}()
	if resp.StatusCode == http.StatusNoContent {
		// HTTP 204 No Content means successful deletion
		slog.Info(fmt.Sprintf("Successfully deleted feed with ID %d", feedId))
		return nil
	} else {
		slog.Debug(fmt.Sprintf("Got response %s with response code %d when deleting feed ID %d", resp.Status, resp.StatusCode, feedId))
		return fmt.Errorf("failed to delete feed, status code: %d", resp.StatusCode)
	}
}
