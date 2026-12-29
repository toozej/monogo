package api

import (
	"encoding/json"
	"testing"
)

func TestDemo(t *testing.T) {
	const playlist = `[
 {"artistName":"River Ensemble","trackName":"Blue Bridge","collectionName":"Postcards","_start_time":"2025-01-02T20:10:00Z"},
 {"artistName":"Rose City Quartet","trackName":"Sunday Walk","_start_time":"2025-01-02T20:15:00Z"}
 ]`
	var tracks APIResponse
	if err := json.Unmarshal([]byte(playlist), &tracks); err != nil {
		t.Fatal(err)
	}
	songs, err := createTestClient().parseResponse(tracks)
	if err != nil {
		t.Fatal(err)
	}
	if len(songs.Songs) != len(tracks) {
		t.Fatal("Expected two songs in the playlist")
	}
	t.Log("Playlist from a sample KMHD response:")
	for _, song := range songs.Songs {
		t.Log(song.PlayedAt.UTC().Format("15:04 UTC"), song.String())
	}
}
