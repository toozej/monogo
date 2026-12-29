package search

import (
	"strings"
	"testing"

	"github.com/PuerkitoBio/goquery"
)

func TestDemo(t *testing.T) {
	const stores = `<table>
 <tr class="row"><td>101</td><td>Portland</td><td></td><td></td><td></td><td></td><td class="qty">3</td><td>2 Miles</td></tr>
 <tr class="row"><td>102</td><td>Tigard</td><td></td><td></td><td></td><td></td><td class="qty">0</td><td>4 Miles</td></tr>
 <tr class="row"><td>103</td><td>Salem</td><td></td><td></td><td></td><td></td><td class="qty">5</td><td>45 Miles</td></tr>
 </table>`
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(stores))
	if err != nil {
		t.Fatal(err)
	}
	product := ProductInfo{Name: "Sample gin", ItemCode: "123", BottlePrice: "$25"}
	for i, radius := range []int{10, 50} {
		results := extractResults(doc, product, radius)
		t.Logf("Stores with stock within %d miles:", radius)
		for _, item := range results {
			t.Logf("%s: %s at %s", item.Store, item.Name, item.Price)
		}
		if len(results) != i+1 {
			t.Fatalf("Unexpected stores: %v", results)
		}
	}
}
