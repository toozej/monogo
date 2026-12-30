package cmd

import (
	"bytes"
	"io"
	"os"
	"testing"

	"log/slog"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/toozej/monogo/pkg/logging"
)

func TestMain(m *testing.M) {
	_ = os.Setenv("MUSIC_CLIENT", "youtube")
	_ = os.Setenv("YOUTUBEMUSIC_COOKIE", "SAPISID=test")
	os.Exit(m.Run())
}

// TestExecute is difficult to unit test due to os.Exit calls, so we skip it

func TestRootCmdRun(t *testing.T) {
	// Capture log output
	var buf bytes.Buffer
	original := slog.Default()
	defer slog.SetDefault(original)
	slog.SetDefault(logging.NewLoggerWithWriter(&buf, logging.Config{}))

	// Create a test command
	cmd := &cobra.Command{}
	args := []string{}

	// Call the function
	rootCmdRun(cmd, args)

	// Check that log contains expected messages
	output := buf.String()
	assert.Contains(t, output, "Use 'kmhd2playlist sync' to sync KMHD playlist to Spotify")
	assert.Contains(t, output, "Use 'kmhd2playlist search <query>' to search for songs")
}

func TestRootCmdPreRun(t *testing.T) {
	tests := []struct {
		name     string
		debug    bool
		expected slog.Level
	}{
		{
			name:     "debug false",
			debug:    false,
			expected: slog.LevelInfo, // default level
		},
		{
			name:     "debug true",
			debug:    true,
			expected: slog.LevelDebug,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Save original debug and restore after test
			origDebug := debug
			defer func() { debug = origDebug }()

			// Set test debug value
			debug = tt.debug

			// Create a test command
			cmd := &cobra.Command{}
			args := []string{}

			// Call the function
			rootCmdPreRun(cmd, args)

			// Check log level
			assert.True(t, slog.Default().Enabled(t.Context(), tt.expected))
			assert.False(t, slog.Default().Enabled(t.Context(), tt.expected-1))

			// Check that conf is loaded (basic check)
			require.NotNil(t, conf)
		})
	}
}

func TestMetadataCommandsDoNotRequireConfig(t *testing.T) {
	t.Setenv("MUSIC_CLIENT", "")
	t.Setenv("SPOTIFY_CLIENT_ID", "")
	t.Setenv("SPOTIFY_CLIENT_SECRET", "")
	t.Setenv("SPOTIFY_REDIRECT_URI", "")
	t.Setenv("YOUTUBEMUSIC_COOKIE", "")

	rootCmd.SetOut(io.Discard)
	t.Cleanup(func() {
		rootCmd.SetArgs(nil)
		rootCmd.SetOut(os.Stdout)
	})

	for _, args := range [][]string{{"completion", "bash"}, {"man"}, {"version"}} {
		t.Run(args[0], func(t *testing.T) {
			rootCmd.SetArgs(args)
			assert.NoError(t, rootCmd.Execute())
		})
	}
}

func TestInit(t *testing.T) {
	// Test that init has been called by checking rootCmd has expected flags
	flag := rootCmd.PersistentFlags().Lookup("debug")
	require.NotNil(t, flag)
	assert.Equal(t, "d", flag.Shorthand)
	assert.Equal(t, "Enable debug-level logging", flag.Usage)

	// Check that subcommands are added
	subcommands := rootCmd.Commands()
	require.Greater(t, len(subcommands), 0)

	// Debug: print all subcommands
	for _, subcmd := range subcommands {
		t.Logf("Found subcommand: %s", subcmd.Use)
	}

	// Check for expected subcommands (at least sync and search)
	foundSync := false
	foundSearch := false
	for _, subcmd := range subcommands {
		if subcmd.Use == "sync" {
			foundSync = true
		}
		if subcmd.Use == "search [query]" {
			foundSearch = true
		}
	}
	assert.True(t, foundSync, "sync subcommand should be present")
	assert.True(t, foundSearch, "search subcommand should be present")
}
