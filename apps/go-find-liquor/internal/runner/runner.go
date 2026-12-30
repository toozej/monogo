package runner

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"sync"
	"time"

	"log/slog"

	"github.com/toozej/monogo/apps/go-find-liquor/internal/config"
	"github.com/toozej/monogo/apps/go-find-liquor/internal/notification"
	"github.com/toozej/monogo/apps/go-find-liquor/internal/search"
)

// Runner interface defines the contract for all runner implementations
type Runner interface {
	Start(ctx context.Context) error
	Stop()
	RunOnce(ctx context.Context) error
	// GetUserCount returns the number of configured users (for testing)
	GetUserCount() int
	// HasUser returns true if a user with the given name is configured (for testing)
	HasUser(name string) bool
}

// userRunner executes periodic searches for a single user (internal implementation)
type userRunner struct {
	userConfig  config.UserConfig
	searcher    itemSearcher
	notifier    itemNotifier
	stopChan    chan struct{}
	stopOnce    sync.Once
	runningCh   chan struct{}
	searchWG    sync.WaitGroup
	interval    time.Duration
	commonItems []string
}

type itemSearcher interface {
	SearchItem(ctx context.Context, item, zipcode string, distance int) ([]search.LiquorItem, error)
}

type itemNotifier interface {
	NotifyFoundItems(ctx context.Context, items []search.LiquorItem) error
	NotifyHeartbeat(ctx context.Context, healthCheckItem string, healthCheckFound bool) error
}

// newUserRunner creates a new user runner with the given user configuration (internal function)
func newUserRunner(userConfig config.UserConfig, interval time.Duration, userAgent, browserURL string, commonItems []string) (*userRunner, error) {
	// Initialize the searcher
	searcher := search.NewSearcher(userAgent, browserURL)

	// Initialize notification manager for this user
	notifier, err := notification.NewNotificationManager(userConfig.Notifications)
	if err != nil {
		return nil, fmt.Errorf("failed to create notification manager for user '%s': %w", userConfig.Name, err)
	}

	return &userRunner{
		userConfig:  userConfig,
		searcher:    searcher,
		notifier:    notifier,
		stopChan:    make(chan struct{}),
		runningCh:   make(chan struct{}, 1),
		interval:    interval,
		commonItems: commonItems,
	}, nil
}

// start begins periodic searches for this user (internal method)
func (ur *userRunner) start(ctx context.Context) error {
	slog.Info(fmt.Sprintf("Starting search runner for user '%s'", ur.userConfig.Name))
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	launchSearch := func() bool {
		select {
		case ur.runningCh <- struct{}{}:
		default:
			return false
		}
		ur.searchWG.Add(1)
		go func() {
			defer ur.searchWG.Done()
			defer func() {
				<-ur.runningCh
			}()

			if err := ur.runSearch(runCtx, true); err != nil && !errors.Is(err, context.Canceled) {
				slog.Error(fmt.Sprintf("Search failed for user '%s': %v", ur.userConfig.Name, err))
			}
		}()
		return true
	}

	launchSearch()

	// Setup ticker for recurring searches
	ticker := time.NewTicker(ur.interval)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			if !launchSearch() {
				slog.Warn(fmt.Sprintf("Previous search still running for user '%s', skipping", ur.userConfig.Name))
			}
		case <-ur.stopChan:
			slog.Info(fmt.Sprintf("Stopping search runner for user '%s'", ur.userConfig.Name))
			cancel()
			ur.searchWG.Wait()
			return nil
		case <-ctx.Done():
			slog.Info(fmt.Sprintf("Context cancelled for user '%s'", ur.userConfig.Name))
			cancel()
			ur.searchWG.Wait()
			return nil
		}
	}
}

// runSearch performs a single search for all items for this user
// Collects all found items before sending notifications
// If withHealthCheck is true, a random common item is also searched as a health check
func (ur *userRunner) runSearch(ctx context.Context, withHealthCheck bool) error {
	if len(ur.userConfig.Items) == 0 {
		return fmt.Errorf("user '%s' has no items to search for", ur.userConfig.Name)
	}

	if ur.userConfig.Zipcode == "" {
		return fmt.Errorf("user '%s' has no zipcode configured", ur.userConfig.Name)
	}

	slog.Info(fmt.Sprintf("Starting search for user '%s': %d items within %d miles of %s",
		ur.userConfig.Name, len(ur.userConfig.Items), ur.userConfig.Distance, ur.userConfig.Zipcode))

	var allFoundItems []search.LiquorItem
	var runErr error

	for itemIndex, item := range ur.userConfig.Items {
		// Create a context with timeout for this item
		itemCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)

		slog.Info(fmt.Sprintf("User '%s' searching for item: %s", ur.userConfig.Name, item))

		// Search for the item
		results, err := ur.searcher.SearchItem(itemCtx, item, ur.userConfig.Zipcode, ur.userConfig.Distance)
		cancel()
		if err != nil {
			slog.Error(fmt.Sprintf("Failed to search for %s for user '%s': %v", item, ur.userConfig.Name, err))
			runErr = errors.Join(runErr, fmt.Errorf("search item %q for user %q: %w", item, ur.userConfig.Name, err))
			continue
		}

		slog.Info(fmt.Sprintf("User '%s' found %d results for %s", ur.userConfig.Name, len(results), item))

		// Collect all found items
		allFoundItems = append(allFoundItems, results...)

		// Random wait between searches to avoid overwhelming the service
		if itemIndex < len(ur.userConfig.Items)-1 {
			randTimeBig := new(big.Int)
			randTimeBig.SetInt64(int64(30))
			randTime, err := rand.Int(rand.Reader, randTimeBig)
			waitTime := time.Duration(0)
			if err == nil {
				waitTime = time.Duration(randTime.Int64()) * time.Second
			}
			slog.Debug(fmt.Sprintf("User '%s' waiting %s before next search", ur.userConfig.Name, waitTime))

			timer := time.NewTimer(waitTime)
			select {
			case <-timer.C:
				// Continue to next item
			case <-ctx.Done():
				timer.Stop()
				return errors.Join(runErr, ctx.Err())
			}
		}
	}

	// Send notifications for all found items (condensed or individual based on user config)
	if len(allFoundItems) > 0 {
		if err := ur.notifier.NotifyFoundItems(ctx, allFoundItems); err != nil {
			slog.Warn(fmt.Sprintf("Failed to send notifications for user '%s': %v", ur.userConfig.Name, err))
			runErr = errors.Join(runErr, fmt.Errorf("notify findings for user %q: %w", ur.userConfig.Name, err))
		}
	}

	// Send heartbeat notification with optional health check search result
	var healthCheckItem string
	var healthCheckFound bool
	if withHealthCheck {
		healthCheckItem = search.RandomCommonItem(ur.commonItems)
		healthCtx, healthCancel := context.WithTimeout(ctx, 5*time.Minute)

		slog.Info(fmt.Sprintf("User '%s' running health check search for common item: %s", ur.userConfig.Name, healthCheckItem))
		healthResults, err := ur.searcher.SearchItem(healthCtx, healthCheckItem, ur.userConfig.Zipcode, ur.userConfig.Distance)
		healthCancel()
		if err != nil {
			slog.Warn(fmt.Sprintf("Health check search failed for user '%s': %v", ur.userConfig.Name, err))
			runErr = errors.Join(runErr, fmt.Errorf("health check for user %q: %w", ur.userConfig.Name, err))
			healthCheckItem = ""
		} else {
			healthCheckFound = len(healthResults) > 0
			if healthCheckFound {
				healthCheckItem = healthResults[0].Name
			}
			slog.Info(fmt.Sprintf("User '%s' health check: searched for '%s', found %d results", ur.userConfig.Name, healthCheckItem, len(healthResults)))
		}
	}

	if err := ur.notifier.NotifyHeartbeat(ctx, healthCheckItem, healthCheckFound); err != nil {
		slog.Warn(fmt.Sprintf("Failed to send heartbeat notification for user '%s': %v", ur.userConfig.Name, err))
		runErr = errors.Join(runErr, fmt.Errorf("notify heartbeat for user %q: %w", ur.userConfig.Name, err))
	}

	slog.Info(fmt.Sprintf("Search completed for user '%s', next search in %s", ur.userConfig.Name, ur.interval))
	return runErr
}

// stop halts the user runner (internal method)
func (ur *userRunner) stop() {
	ur.stopOnce.Do(func() { close(ur.stopChan) })
}

// runOnce performs a single search and returns for this user (internal method)
func (ur *userRunner) runOnce(ctx context.Context) error {
	return ur.runSearch(ctx, false)
}

// SearchRunner manages search execution for one or more users
type SearchRunner struct {
	config      config.Config
	userRunners map[string]*userRunner
	stopChan    chan struct{}
	stopOnce    sync.Once
	mu          sync.RWMutex
}

// NewRunner creates a new runner with the given configuration
// Supports both single-user and multi-user configurations
func NewRunner(cfg config.Config) (*SearchRunner, error) {
	if len(cfg.Users) == 0 {
		return nil, fmt.Errorf("no users configured")
	}
	if cfg.Interval <= 0 {
		return nil, fmt.Errorf("interval must be positive")
	}

	userRunners := make(map[string]*userRunner)

	// Extract common item search strings from config (use code if set, otherwise name)
	var commonItemSearches []string
	for _, ci := range cfg.CommonItems {
		if ci.Code != "" {
			commonItemSearches = append(commonItemSearches, ci.Code)
		} else if ci.Name != "" {
			commonItemSearches = append(commonItemSearches, ci.Name)
		}
	}

	// Create userRunner for each user
	seenUsers := make(map[string]struct{}, len(cfg.Users))
	for _, userConfig := range cfg.Users {
		if _, exists := seenUsers[userConfig.Name]; exists {
			return nil, fmt.Errorf("duplicate user name %q", userConfig.Name)
		}
		seenUsers[userConfig.Name] = struct{}{}
		userRunner, err := newUserRunner(userConfig, cfg.Interval, cfg.UserAgent, cfg.BrowserURL, commonItemSearches)
		if err != nil {
			return nil, fmt.Errorf("failed to create user runner for '%s': %w", userConfig.Name, err)
		}
		userRunners[userConfig.Name] = userRunner
	}

	return &SearchRunner{
		config:      cfg,
		userRunners: userRunners,
		stopChan:    make(chan struct{}),
	}, nil
}

// Start begins concurrent searches for all users
func (sr *SearchRunner) Start(ctx context.Context) error {
	sr.mu.RLock()
	userCount := len(sr.userRunners)
	sr.mu.RUnlock()

	slog.Info(fmt.Sprintf("Starting search runner with %d users", userCount))

	// Create a context that can be cancelled
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	// Channel to collect errors from user runners
	errChan := make(chan error, userCount)

	// Start each user runner in its own goroutine
	sr.mu.RLock()
	for userName, ur := range sr.userRunners {
		go func(name string, runner *userRunner) {
			slog.Info(fmt.Sprintf("Starting user runner for '%s'", name))
			if err := runner.start(ctx); err != nil {
				slog.Error(fmt.Sprintf("User runner for '%s' failed: %v", name, err))
				errChan <- fmt.Errorf("user '%s': %w", name, err)
			} else {
				slog.Info(fmt.Sprintf("User runner for '%s' completed", name))
				errChan <- nil
			}
		}(userName, ur)
	}
	sr.mu.RUnlock()

	// Wait for stop signal or context cancellation
	select {
	case <-sr.stopChan:
		slog.Info("SearchRunner received stop signal")
		cancel() // Cancel context to stop all user runners
	case <-ctx.Done():
		slog.Info("SearchRunner context cancelled")
	}

	// Stop all user runners
	sr.mu.RLock()
	for userName, ur := range sr.userRunners {
		slog.Info(fmt.Sprintf("Stopping user runner for '%s'", userName))
		ur.stop()
	}
	sr.mu.RUnlock()

	// Wait for all user runners to complete.
	var startErr error
	completedUsers := 0
	for completedUsers < userCount {
		err := <-errChan
		if err != nil {
			slog.Error(fmt.Sprintf("User runner error: %v", err))
			startErr = errors.Join(startErr, err)
		}
		completedUsers++
	}

	slog.Info("All user runners stopped")
	return startErr
}

// Stop halts all user runners
func (sr *SearchRunner) Stop() {
	sr.stopOnce.Do(func() { close(sr.stopChan) })
}

// RunOnce performs a single search for all users and returns
func (sr *SearchRunner) RunOnce(ctx context.Context) error {
	sr.mu.RLock()
	userCount := len(sr.userRunners)
	sr.mu.RUnlock()

	slog.Info(fmt.Sprintf("Running single search for %d users", userCount))

	// Channel to collect errors from user runners
	errChan := make(chan error, userCount)

	// Run search for each user concurrently
	sr.mu.RLock()
	for userName, ur := range sr.userRunners {
		go func(name string, runner *userRunner) {
			slog.Info(fmt.Sprintf("Running single search for user '%s'", name))
			if err := runner.runOnce(ctx); err != nil {
				slog.Error(fmt.Sprintf("Single search failed for user '%s': %v", name, err))
				errChan <- fmt.Errorf("user '%s': %w", name, err)
			} else {
				slog.Info(fmt.Sprintf("Single search completed for user '%s'", name))
				errChan <- nil
			}
		}(userName, ur)
	}
	sr.mu.RUnlock()

	// Wait for all searches to complete
	var runErr error
	completedUsers := 0
	for completedUsers < userCount {
		err := <-errChan
		if err != nil {
			slog.Error(fmt.Sprintf("User search error: %v", err))
			runErr = errors.Join(runErr, err)
		}
		completedUsers++
	}
	if ctx.Err() != nil {
		runErr = errors.Join(runErr, ctx.Err())
	}

	slog.Info("All user searches completed")
	return runErr
}

// GetUserCount returns the number of configured users (for testing)
func (sr *SearchRunner) GetUserCount() int {
	sr.mu.RLock()
	defer sr.mu.RUnlock()
	return len(sr.userRunners)
}

// HasUser returns true if a user with the given name is configured (for testing)
func (sr *SearchRunner) HasUser(name string) bool {
	sr.mu.RLock()
	defer sr.mu.RUnlock()
	_, exists := sr.userRunners[name]
	return exists
}
