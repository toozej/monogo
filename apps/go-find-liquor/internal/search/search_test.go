package search

import (
	"context"
	"strings"
	"testing"

	"github.com/PuerkitoBio/goquery"
)

func TestSearchItemHonorsCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	searcher := NewSearcher("", "http://127.0.0.1:9222")
	if _, err := searcher.SearchItem(ctx, "item", "97201", 10); err == nil {
		t.Fatal("SearchItem() error = nil, want context cancellation")
	}
}

func TestSearchItemRejectsInvalidInputsBeforeNetworkCall(t *testing.T) {
	searcher := NewSearcher("", "http://127.0.0.1:9222")
	tests := []struct {
		name     string
		item     string
		zipcode  string
		distance int
	}{
		{name: "blank item", item: " ", zipcode: "97201", distance: 10},
		{name: "blank zipcode", item: "item", zipcode: "\t", distance: 10},
		{name: "zero distance", item: "item", zipcode: "97201", distance: 0},
		{name: "negative distance", item: "item", zipcode: "97201", distance: -1},
		{name: "unsupported distance", item: "item", zipcode: "97201", distance: 61},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := searcher.SearchItem(context.Background(), tt.item, tt.zipcode, tt.distance); err == nil {
				t.Fatal("SearchItem() error = nil")
			}
		})
	}
}

func TestParseHTMLRejectsOversizedBody(t *testing.T) {
	if _, err := parseHTML(strings.Repeat("x", maxHTMLBytes+1)); err == nil {
		t.Fatal("parseHTML() error = nil")
	}
}

func TestSearchRadius(t *testing.T) {
	for distance, want := range map[int]int{1: 2, 2: 2, 3: 5, 10: 10, 15: 30, 30: 30, 31: 60, 60: 60} {
		if got := searchRadius(distance); got != want {
			t.Errorf("searchRadius(%d) = %d, want %d", distance, got, want)
		}
	}
}

func TestExtractResultsRequiresPositiveIntegerQuantity(t *testing.T) {
	html := `<table>
	<tr class="row"><td><span class="link">1</span></td><td>Portland</td><td></td><td></td><td></td><td></td><td class="qty"></td><td>2.0 Miles</td></tr>
	<tr class="row"><td><span class="link">2</span></td><td>Salem</td><td></td><td></td><td></td><td></td><td class="qty">unknown</td><td>2.0 Miles</td></tr>
	<tr class="row"><td><span class="link">3</span></td><td>Eugene</td><td></td><td></td><td></td><td></td><td class="qty">0</td><td>2.0 Miles</td></tr>
	<tr class="row"><td><span class="link">4</span></td><td>Bend</td><td></td><td></td><td></td><td></td><td class="qty">2</td><td>9.2 Miles</td></tr>
	<tr class="row"><td><span class="link">5</span></td><td>Albany</td><td></td><td></td><td></td><td></td><td class="qty">20</td><td>15.1 Miles</td></tr>
	</table>`
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(html))
	if err != nil {
		t.Fatal(err)
	}
	got := extractResults(doc, ProductInfo{Name: "Whiskey", ItemCode: "123", BottlePrice: "$10"}, 10)
	if len(got) != 1 || got[0].Store != "4 - Bend" {
		t.Fatalf("extractResults() = %+v, want only positive integer quantity", got)
	}
}

func TestRandomCommonItem(t *testing.T) {
	item := RandomCommonItem(nil)
	if item == "" {
		t.Error("RandomCommonItem(nil) returned empty string")
	}

	found := false
	for _, ci := range DefaultCommonItems {
		if ci == item {
			found = true
			break
		}
	}

	if !found {
		t.Errorf("RandomCommonItem(nil) returned '%s' which is not in DefaultCommonItems list", item)
	}
}

func TestRandomCommonItemWithCustomList(t *testing.T) {
	customItems := []string{"ITEM_A", "ITEM_B", "ITEM_C"}
	item := RandomCommonItem(customItems)

	found := false
	for _, ci := range customItems {
		if ci == item {
			found = true
			break
		}
	}

	if !found {
		t.Errorf("RandomCommonItem() returned '%s' which is not in custom list", item)
	}
}

func TestDefaultCommonItemsNotEmpty(t *testing.T) {
	if len(DefaultCommonItems) == 0 {
		t.Error("DefaultCommonItems list should not be empty")
	}
}

func TestRandomCommonItemDistribution(t *testing.T) {
	results := make(map[string]int)
	iterations := 1000

	for i := 0; i < iterations; i++ {
		item := RandomCommonItem(nil)
		results[item]++
	}

	if len(results) < 2 {
		t.Errorf("Expected randomness across items, but only %d unique item(s) selected in %d iterations", len(results), iterations)
	}
}
