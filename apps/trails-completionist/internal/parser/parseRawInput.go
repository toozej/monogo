package parser

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"

	"log/slog"

	"github.com/toozej/monogo/apps/trails-completionist/internal/types"
)

// Fetch the file contents
func fetchFile(filename string) (*os.File, error) {
	f, err := os.Open(filename) // #nosec G304
	if err != nil {
		return nil, err
	}
	if slog.Default().Enabled(context.Background(), slog.LevelDebug) {
		fileContents, _ := os.ReadFile(filename) // #nosec G304
		bytesReader := bytes.NewReader(fileContents)
		bufReader := bufio.NewReader(bytesReader)
		lineOne, _, _ := bufReader.ReadLine()
		slog.Info(fmt.Sprintf("first line of file contents:\n %s\n", string(lineOne)))
	}
	return f, err
}

// Extract trail information from file contents
func extractTrailInfo(file *os.File) ([]types.Trail, error) {
	var trails []types.Trail
	var currentTrail types.Trail
	seen := map[string]bool{}

	// Read file in batches of 3 lines and parse trail information
	scanner := bufio.NewScanner(file)
	var lines []string
	for scanner.Scan() {
		line := scanner.Text()
		line = strings.TrimSpace(line)
		// Check if the line is not empty
		if line != "" {
			lines = append(lines, line)

			// Check if we have collected 3 lines (one trail object from raw input file)
			if len(lines) == 3 {
				// Parse the trail information
				currentTrail = types.Trail{
					Name:           parseTrailName(lines[0]),
					Park:           parseTrailPark(lines[2]),
					Type:           parseTrailType(lines[1]),
					Length:         parseTrailLength(lines[1]),
					URL:            parseTrailURL(""),
					Completed:      false,
					CompletionDate: "",
				}
				if currentTrail.Type == "" {
					return nil, fmt.Errorf("invalid type and length for trail %q: %s", currentTrail.Name, lines[1])
				}
				currentTrail.ID = fmt.Sprintf("text/%q/%q/%s/%s", currentTrail.Park, currentTrail.Name, currentTrail.Type, currentTrail.Length)
				currentTrail.Source = "Text input"
				if !seen[currentTrail.ID] {
					trails = append(trails, currentTrail)
					seen[currentTrail.ID] = true
				}

				// Reset the lines slice for the next batch
				lines = nil
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	if len(lines) != 0 {
		return nil, fmt.Errorf("incomplete trail record: got %d of 3 required lines", len(lines))
	}

	return trails, nil
}

func parseTrailName(input string) string {
	return strings.TrimSpace(input)
}

var typeAndLength = regexp.MustCompile(`^(\S+)\s+(\d+(\.\d+)?)\s+miles$`)
var parkPattern = regexp.MustCompile(`>\s*([^>]+)$`)

func parseTrailType(input string) string {
	// Regular expression to parse trail type and length
	re := typeAndLength

	// FindStringSubmatch returns a slice of strings containing the text of the leftmost match
	match := re.FindStringSubmatch(input)

	var trailType string
	if len(match) == 4 {
		trailType = match[1]
	} else {
		trailType = ""
	}

	return trailType
}

func parseTrailLength(input string) string {
	// Regular expression to parse trail type and length
	re := typeAndLength

	// FindStringSubmatch returns a slice of strings containing the text of the leftmost match
	match := re.FindStringSubmatch(input)

	var trailLength string
	if len(match) == 4 {
		trailLength = match[2]
	} else {
		trailLength = "0.0 miles"
	}

	return trailLength
}

func parseTrailPark(input string) string {
	// Regular expression to parse trail park
	re := parkPattern

	// FindStringSubmatch returns a slice of strings containing the text of the leftmost match
	match := re.FindStringSubmatch(input)

	var trailPark string
	if len(match) == 2 {
		trailPark = match[1]
	} else {
		trailPark = ""
	}

	return trailPark
}

// TODO: implement parseTrailURL function once I have a better input dataset which includes URL links to trails
func parseTrailURL(input string) string {
	return input
}

func ParseTrailsFromRawInputFile(filename string) ([]types.Trail, error) {
	f, err := fetchFile(filename)
	if err != nil {
		return []types.Trail{}, err
	}

	trails, parseErr := extractTrailInfo(f)
	closeErr := f.Close()
	if parseErr != nil {
		return []types.Trail{}, parseErr
	}
	if closeErr != nil {
		return []types.Trail{}, fmt.Errorf("closing raw input file: %w", closeErr)
	}

	return trails, nil
}
