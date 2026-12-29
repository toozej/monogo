package rss2socials

import (
	"testing"

	"github.com/toozej/monogo/apps/rss2socials/internal/config"
	"github.com/toozej/monogo/apps/rss2socials/internal/rss"
)

func TestDemo(t *testing.T) {
	posts := []rss.RSSItem{
		{Title: "Draft: next release", Link: "https://example.org/preview"},
		{Title: "Release notes", Link: "https://example.org/release", PubDate: "Mon, 02 Jan 2006 12:00:00 GMT"},
		{Title: "Release notes with corrections", Link: "https://example.org/release", PubDate: "Tue, 03 Jan 2006 12:00:00 GMT"},
	}
	t.Log("Sample feed with one draft and two versions of the same article:")
	for _, post := range posts {
		t.Log(post.Title, post.Link)
	}
	filtered := filteredPosts(posts, config.Config{SkipPrefixCategories: []string{"Draft:"}})
	if len(filtered) != 1 || filtered[0].Title != posts[2].Title {
		t.Fatalf("Unexpected posts: %v", filtered)
	}
	t.Log("Preview after skipping drafts and removing duplicate links:")
	t.Log(filtered[0].Title, filtered[0].Link)
}
