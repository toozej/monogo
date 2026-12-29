package scraper

import (
	"slices"
	"testing"

	"github.com/sirupsen/logrus"
)

func TestDemo(t *testing.T) {
	const lineup = "Juniper Lane\nThe Quiet Hours\nJuniper Lane"
	t.Logf("Sample concert lineup:\n%s", lineup)
	extractor := NewPatternArtistExtractor(logrus.New())
	// Each line in the lineup contains one artist.
	extractor.strategies = []ExtractionStrategy{&LineByLineStrategy{}}
	artists, err := extractor.ExtractArtists(lineup)
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(artists)
	t.Log("Unique artists for the playlist:", artists)
	if !slices.Equal(artists, []string{"Juniper Lane", "The Quiet Hours"}) {
		t.Fatalf("Expected two distinct artists, got %v", artists)
	}
}
