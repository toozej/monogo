//go:build e2e

package search

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

func TestE2ESearchItem(t *testing.T) {
	searcher := NewSearcher("", os.Getenv("GFL_BROWSER_URL"))

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	results, err := searcher.SearchItem(ctx, "99900014675", "97202", 15)
	if err != nil {
		t.Fatalf("SearchItem failed: %v", err)
	}

	if len(results) == 0 {
		t.Fatal("SearchItem returned 0 results for item 99900014675 (JACK DANIELS #7 BL LABEL), expected at least 1")
	}

	first := results[0]

	if first.Name == "" {
		t.Error("LiquorItem.Name is empty")
	}
	if !strings.Contains(first.Name, "JACK DANIELS") {
		t.Errorf("LiquorItem.Name = %q, expected to contain 'JACK DANIELS'", first.Name)
	}

	if first.Code == "" {
		t.Error("LiquorItem.Code is empty")
	}

	if first.Store == "" {
		t.Error("LiquorItem.Store is empty")
	}

	if first.Price == "" {
		t.Error("LiquorItem.Price is empty")
	}
	if !strings.HasPrefix(first.Price, "$") {
		t.Errorf("LiquorItem.Price = %q, expected to start with '$'", first.Price)
	}

	if first.Date.IsZero() {
		t.Error("LiquorItem.Date is zero")
	}
}

func TestE2EAgeVerification(t *testing.T) {
	const userAgent = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/160.0.0.0 Safari/537.36"
	searcher := NewSearcher(userAgent, os.Getenv("GFL_BROWSER_URL"))

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	browser, closeBrowser, err := searcher.openBrowser(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer closeBrowser()
	if err := searcher.ageVerification(browser); err != nil {
		t.Fatalf("Age verification failed: %v", err)
	}
	got, err := chromedp.Run(browser, chromedp.Evaluate[string]("navigator.userAgent"))
	if err != nil {
		t.Fatal(err)
	}
	if got != userAgent {
		t.Errorf("User agent = %q, want %q", got, userAgent)
	}
}

func TestE2EExtractProductInfo(t *testing.T) {
	searcher := NewSearcher("", os.Getenv("GFL_BROWSER_URL"))

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	results, err := searcher.SearchItem(ctx, "99900014675", "97202", 15)
	if err != nil {
		t.Fatalf("SearchItem failed: %v", err)
	}

	if len(results) == 0 {
		t.Fatal("No results returned for the common item")
	}

	first := results[0]

	if first.Code != "0146B" {
		t.Errorf("LiquorItem.Code = %q, expected '0146B' (short code from parentheses)", first.Code)
	}

	if !strings.HasPrefix(first.Price, "$") {
		t.Errorf("LiquorItem.Price = %q, expected a dollar amount", first.Price)
	}
}

func TestE2ESearchItemNonExistent(t *testing.T) {
	searcher := NewSearcher("", os.Getenv("GFL_BROWSER_URL"))

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	results, err := searcher.SearchItem(ctx, "NONEXISTENT_ITEM_12345", "97202", 15)
	if err != nil {
		t.Fatalf("SearchItem for non-existent item returned error: %v", err)
	}

	if len(results) != 0 {
		t.Errorf("SearchItem for non-existent item returned %d results, expected 0", len(results))
	}
}

func TestE2ESearchItemByName(t *testing.T) {
	searcher := NewSearcher("", os.Getenv("GFL_BROWSER_URL"))
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	results, err := searcher.SearchItem(ctx, "JACK DANIELS #7 BL LABEL", "97202", 2)
	if err != nil {
		t.Fatal(err)
	}
	codes := make(map[string]bool)
	for _, result := range results {
		if !strings.Contains(result.Name, "JACK DANIELS") {
			t.Errorf("Unexpected product: %q", result.Name)
		}
		codes[result.Code] = true
	}
	if len(codes) < 2 {
		t.Fatalf("Expected multiple product sizes, got %d item codes", len(codes))
	}
}
