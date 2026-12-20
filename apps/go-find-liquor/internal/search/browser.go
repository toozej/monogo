package search

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/remote"
	log "github.com/sirupsen/logrus"
)

const (
	baseURL      = "https://www.oregonliquorsearch.com/"
	maxHTMLBytes = 5 << 20
	// The largest radius in the OLCC search form is 60 miles.
	MaxDistance = 60
)

// Searcher uses Chromium to submit the site's JavaScript search form.
type Searcher struct {
	userAgent  string
	browserURL string
}

func NewSearcher(userAgent, browserURL string) *Searcher {
	return &Searcher{userAgent: userAgent, browserURL: browserURL}
}

// openBrowser starts a local browser or connects to a remote browser.
// Each search gets its own cookies and tab, including concurrent user searches.
func (s *Searcher) openBrowser(ctx context.Context) (context.Context, context.CancelFunc, error) {
	if s.browserURL == "" {
		browser, cancel := chromedp.NewContext(ctx)
		if err := chromedp.Do(browser); err != nil {
			cancel()
			return nil, nil, fmt.Errorf("start Chromium: %w", err)
		}
		return browser, cancel, nil
	}

	// Compose can start the app before the browser accepts connections.
	for attempt := 0; ; attempt++ {
		allocator, stop := remote.NewAllocator(ctx, s.browserURL)
		browser, cancel := chromedp.NewContext(allocator, chromedp.WithNewBrowserContext())
		closeBrowser := func() {
			cancel()
			stop()
		}
		err := chromedp.Do(browser)
		if err == nil {
			return browser, closeBrowser, nil
		}
		closeBrowser()
		if attempt == 2 {
			return nil, nil, fmt.Errorf("connect to Chromium: %w", err)
		}
		select {
		case <-ctx.Done():
			return nil, nil, ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
}

func (s *Searcher) ageVerification(ctx context.Context) error {
	if s.userAgent != "" {
		err := chromedp.Do(ctx, chromedp.Func(func(ctx context.Context, t *chromedp.Target) error {
			return t.Call(ctx, "Emulation.setUserAgentOverride", map[string]string{
				"userAgent": s.userAgent,
			}, nil)
		}))
		if err != nil {
			return fmt.Errorf("set user agent: %w", err)
		}
	}
	if _, err := navigateDocument(ctx, chromedp.Navigate(baseURL)); err != nil {
		return fmt.Errorf("open OLCC home page: %w", err)
	}
	if _, err := navigateDocument(ctx, chromedp.Click(chromedp.CSS("input[name=btnSubmit]"))); err != nil {
		return fmt.Errorf("submit age verification: %w", err)
	}
	if err := chromedp.Do(ctx, chromedp.WaitVisible(chromedp.CSS("#frmSearch #product"))); err != nil {
		return fmt.Errorf("open search form: %w", err)
	}
	return nil
}

// SearchItem searches by product name or item code. OLCC can return a product
// list or a single product's store inventory.
func (s *Searcher) SearchItem(ctx context.Context, item, zipcode string, distance int) ([]LiquorItem, error) {
	if strings.TrimSpace(item) == "" {
		return nil, fmt.Errorf("item must not be empty")
	}
	if strings.TrimSpace(zipcode) == "" {
		return nil, fmt.Errorf("zipcode must not be empty")
	}
	if distance <= 0 || distance > MaxDistance {
		return nil, fmt.Errorf("distance must be between 1 and %d miles", MaxDistance)
	}

	results, err := s.searchOnce(ctx, item, zipcode, distance)
	var statusErr *responseStatusError
	unavailable := errors.As(err, &statusErr) && statusErr.code == http.StatusServiceUnavailable
	pageTimeout := errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil
	if !unavailable && !pageTimeout {
		return results, err
	}
	// Retry once with a fresh browser session if the site is temporarily unavailable.
	log.Warnf("OLCC search failed: %v. Retry in 10 seconds.", err)
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(10 * time.Second):
		return s.searchOnce(ctx, item, zipcode, distance)
	}
}

func (s *Searcher) searchOnce(ctx context.Context, item, zipcode string, distance int) ([]LiquorItem, error) {
	browser, cancel, err := s.openBrowser(ctx)
	if err != nil {
		return nil, err
	}
	defer cancel()

	if err := s.ageVerification(browser); err != nil {
		return nil, err
	}
	doc, err := submitSearch(browser, item, zipcode, distance)
	if err != nil {
		return nil, err
	}
	if isProductDetails(doc) {
		return collectStores(browser, doc, distance)
	}

	codes, err := collectProductCodes(browser, doc)
	if err != nil {
		return nil, err
	}
	var results []LiquorItem
	for _, code := range codes {
		doc, err := submitSearch(browser, code, zipcode, distance)
		if err != nil {
			return nil, fmt.Errorf("search product %s: %w", code, err)
		}
		stores, err := collectStores(browser, doc, distance)
		if err != nil {
			return nil, fmt.Errorf("read inventory for product %s: %w", code, err)
		}
		results = append(results, stores...)
	}
	return results, nil
}

// searchRadius selects the smallest radius that covers the requested distance.
// Filter the returned store rows to the configured distance.
func searchRadius(distance int) int {
	for _, radius := range []int{2, 5, 10, 30, MaxDistance} {
		if distance <= radius {
			return radius
		}
	}
	return MaxDistance
}

func submitSearch(ctx context.Context, item, zipcode string, distance int) (*goquery.Document, error) {
	if err := chromedp.Do(ctx,
		chromedp.SetValue(chromedp.CSS("#product"), item),
		chromedp.SetValue(chromedp.CSS("#location"), zipcode),
		chromedp.SetValue(chromedp.CSS("#radius"), strconv.Itoa(searchRadius(distance))),
	); err != nil {
		return nil, fmt.Errorf("fill search form: %w", err)
	}
	// Click the real submit button so the site's own JavaScript obtains its
	// reCAPTCHA token and submits the GET form in the same browser session.
	doc, err := navigateDocument(ctx, chromedp.Click(chromedp.CSS("#btnSearch")))
	if err != nil {
		return nil, fmt.Errorf("submit search for %q: %w", item, err)
	}
	return doc, nil
}

func navigateDocument(ctx context.Context, actions ...chromedp.Action[chromedp.Void]) (*goquery.Document, error) {
	pageCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	resp, err := chromedp.RunResponse(pageCtx, actions...)
	if err != nil {
		return nil, fmt.Errorf("wait for OLCC response: %w", err)
	}
	if resp == nil {
		return nil, fmt.Errorf("OLCC did not return a response")
	}
	if resp.Status != http.StatusOK {
		return nil, &responseStatusError{code: int(resp.Status)}
	}
	html, err := chromedp.Run(pageCtx, chromedp.OuterHTML(chromedp.CSS("html")))
	if err != nil {
		return nil, fmt.Errorf("read OLCC response: %w", err)
	}
	return parseHTML(html)
}

type responseStatusError struct {
	code int
}

func (e *responseStatusError) Error() string {
	return fmt.Sprintf("OLCC returned HTTP %d", e.code)
}

func parseHTML(html string) (*goquery.Document, error) {
	if len(html) > maxHTMLBytes {
		return nil, fmt.Errorf("OLCC response exceeds %d-byte limit", maxHTMLBytes)
	}
	return goquery.NewDocumentFromReader(strings.NewReader(html))
}

func isProductDetails(doc *goquery.Document) bool {
	return doc.Find("#product-details").Length() > 0
}

func isProductList(doc *goquery.Document) bool {
	return strings.HasPrefix(strings.TrimSpace(doc.Find("title").First().Text()), "Product List |") &&
		doc.Find("#results-footer").Length() > 0
}

func hasNextPage(doc *goquery.Document) bool {
	return strings.TrimSpace(doc.Find("#pagination a").Last().Text()) == "Next"
}

func nextPage(ctx context.Context) (*goquery.Document, error) {
	return navigateDocument(ctx, chromedp.Click(chromedp.CSS("#pagination a:last-child")))
}

// largerPage uses the OLCC page-size selector to reduce the number of searches.
func largerPage(ctx context.Context, doc *goquery.Document) (*goquery.Document, error) {
	if !hasNextPage(doc) {
		return doc, nil
	}
	options := doc.Find("select[name=pageSize] option")
	largest := options.Last()
	if largest.Length() == 0 || largest.Is("[selected]") {
		return doc, nil
	}
	size, ok := largest.Attr("value")
	if !ok {
		return doc, nil
	}
	// SetValue dispatches the change event that the OLCC selector handles.
	return navigateDocument(ctx, chromedp.SetValue(chromedp.CSS("select[name=pageSize]"), size))
}

func collectProductCodes(ctx context.Context, doc *goquery.Document) ([]string, error) {
	doc, err := largerPage(ctx, doc)
	if err != nil {
		return nil, fmt.Errorf("change product page size: %w", err)
	}
	var codes []string
	seen := make(map[string]bool)
	for {
		if !isProductList(doc) {
			return nil, fmt.Errorf("OLCC returned an unexpected product list")
		}
		rows := doc.Find("table.list tr[title='Click For Details']")
		for _, row := range rows.EachIter() {
			code := strings.TrimSpace(row.Find("td").First().Find("span.link").Text())
			if code == "" {
				return nil, fmt.Errorf("OLCC product list is missing an item code")
			}
			if !seen[code] {
				codes = append(codes, code)
				seen[code] = true
			}
		}
		if !hasNextPage(doc) {
			return codes, nil
		}
		doc, err = nextPage(ctx)
		if err != nil {
			return nil, fmt.Errorf("read next product page: %w", err)
		}
	}
}

func collectStores(ctx context.Context, doc *goquery.Document, distance int) ([]LiquorItem, error) {
	doc, err := largerPage(ctx, doc)
	if err != nil {
		return nil, fmt.Errorf("change store page size: %w", err)
	}
	var results []LiquorItem
	for {
		product := extractProductInfo(doc)
		if !isProductDetails(doc) || product.Name == "" || product.ItemCode == "" || product.BottlePrice == "" {
			return nil, fmt.Errorf("OLCC returned unexpected product details")
		}
		results = append(results, extractResults(doc, product, distance)...)
		if !hasNextPage(doc) {
			return results, nil
		}
		doc, err = nextPage(ctx)
		if err != nil {
			return nil, fmt.Errorf("read next store page: %w", err)
		}
	}
}
