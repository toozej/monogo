package service

import "testing"

func TestDemo(t *testing.T) {
	const subscriptions = `<opml version="2.0"><body>
 <outline title="Field Notes" type="rss" xmlUrl="https://example.org/field.xml"/>
 <outline title="Studio Log" type="rss" xmlUrl="https://example.org/studio.xml"/>
 </body></opml>`
	t.Log("Read two podcast subscriptions from an OPML export.")
	feeds, err := ParseOpml(subscriptions)
	if err != nil {
		t.Fatal(err)
	}
	if len(feeds.Body.Outline) != 2 {
		t.Fatal("Expected two subscriptions")
	}
	for _, feed := range feeds.Body.Outline {
		t.Logf("%s: %s", feed.Title, feed.XMLURL)
	}
}
