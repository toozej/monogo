package search

import (
	"crypto/rand"
	"math/big"
	"strconv"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"
)

// DefaultCommonItems are items that are typically always in stock at OLCC stores,
// used as fallback for health check searches when none are configured.
var DefaultCommonItems = []string{
	"99900046075",
	"99900014675",
	"99900088075",
	"99900054075",
	"99900202175",
	"99900069075",
}

// RandomCommonItem returns a random item from the provided list.
// If the list is empty, it falls back to DefaultCommonItems.
func RandomCommonItem(items []string) string {
	if len(items) == 0 {
		items = DefaultCommonItems
	}
	n, err := rand.Int(rand.Reader, big.NewInt(int64(len(items))))
	if err != nil {
		return items[0]
	}
	return items[n.Int64()]
}

// LiquorItem represents a found liquor item
// with only the information we care about
type LiquorItem struct {
	Name  string
	Code  string
	Store string
	Date  time.Time
	Price string
}

// ProductInfo represents all the possible information about a liquor item
// including the information we don't really care about
type ProductInfo struct {
	ItemCode    string
	Name        string
	BottlePrice string
	CasePrice   string
	Size        string
	Proof       string
	Category    string
}

// extractResults extracts found products from the table and creates a list of found liquor item results
func extractResults(doc *goquery.Document, product ProductInfo, distance int) []LiquorItem {
	var results []LiquorItem

	doc.Find("tr.row, tr.alt-row").Each(func(i int, s *goquery.Selection) {
		// Check if the store has stock
		qtyText := strings.TrimSpace(s.Find("td.qty").Text())
		quantity, err := strconv.Atoi(qtyText)
		if err != nil || quantity <= 0 {
			return // Skip stores with no stock
		}

		tds := s.Find("td")
		miles, err := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(tds.Eq(7).Text()), " Miles"), 64)
		if err != nil || miles < 0 || miles > float64(distance) {
			return
		}
		// The actual table columns are:
		// [0]Store No, [1]Location(City), [2]Address, [3]Zip, [4]Telephone, [5]Store Hours, [6]Qty, [7]Distance
		// Note: Store No (td[0]) contains <noscript><a>...</noscript><span class="link">NNNN</span><noscript>...</noscript>
		// The store number is in <span class="link">, so we prefer that; fall back to full td text.
		storeNoTd := tds.Eq(0)
		storeNo := strings.TrimSpace(storeNoTd.Find("span.link").Text())
		if storeNo == "" {
			storeNo = strings.TrimSpace(storeNoTd.Text())
		}
		location := strings.TrimSpace(tds.Eq(1).Text())

		// Combine store number and city for a meaningful store identifier
		storeName := location
		if storeNo != "" {
			storeName = storeNo + " - " + location
		}

		if storeName != "" {
			results = append(results, LiquorItem{
				Name:  product.Name,
				Code:  product.ItemCode,
				Store: storeName,
				Date:  time.Now(),
				Price: product.BottlePrice,
			})
		}
	})

	return results
}

// extractProductInfo extracts product details from the product-details table
func extractProductInfo(doc *goquery.Document) ProductInfo {
	product := ProductInfo{}

	// Extract product name and item code from the product description
	// The actual HTML contains: "Item\n\t99900014675(0146B):\n\tJACK DANIELS #7 BL LABEL"
	// We need to normalize whitespace before parsing.
	productDescRaw := doc.Find("#product-desc h2").Text()
	// Normalize whitespace: replace tabs/newlines with spaces, collapse multiple spaces
	productDesc := strings.TrimSpace(strings.Join(strings.Fields(productDescRaw), " "))
	if productDesc != "" {
		// Parse "Item 99900733075(7330B): MICHTER'S STRAIGHT RYE"
		parts := strings.SplitN(productDesc, ":", 2)
		if len(parts) == 2 {
			// Extract the item code from "Item 99900014675(0146B)"
			itemParts := strings.Split(parts[0], " ")
			if len(itemParts) >= 2 {
				fullCode := itemParts[1]
				// Extract the code in parentheses if it exists
				codeInParens := ""
				if i := strings.Index(fullCode, "("); i != -1 {
					if j := strings.Index(fullCode, ")"); j != -1 && j > i {
						codeInParens = fullCode[i+1 : j]
					}
				}

				if codeInParens != "" {
					product.ItemCode = codeInParens
				} else {
					product.ItemCode = fullCode
				}
			}

			// Extract the product name
			product.Name = strings.TrimSpace(parts[1])
		}
	}

	// Extract product details from the table.
	// The actual HTML table has multi-row layout where <th> and <td> are
	// siblings within each <tr>, e.g.:
	//   <tr><th>Category:</th><td>DOMESTIC WHISKEY</td><th>Age:</th><td> </td></tr>
	//   <tr><th>Size:</th><td>750 ML</td><th>Case Price:</th><td>$275.40</td></tr>
	//   <tr><th>Proof:</th><td>80.0</td><th>Bottle Price:</th><td>$22.95</td></tr>
	// The product description <th> with colspan="4" has no following <td>,
	// so we skip it by checking that th.Next() has elements.
	doc.Find("#product-details tr").Each(func(i int, s *goquery.Selection) {
		s.Find("th").Each(func(j int, th *goquery.Selection) {
			next := th.Next()
			if next.Length() == 0 {
				return // Skip <th> elements without a following sibling (e.g., product-desc)
			}
			// Only process if the next sibling is a <td>
			if !next.Is("td") {
				return
			}
			label := strings.TrimSpace(th.Text())
			value := strings.TrimSpace(next.Text())
			switch label {
			case "Bottle Price:":
				product.BottlePrice = value
			case "Case Price:":
				product.CasePrice = value
			case "Size:":
				product.Size = value
			case "Proof:":
				product.Proof = value
			case "Category:":
				product.Category = value
			}
		})
	})

	return product
}
