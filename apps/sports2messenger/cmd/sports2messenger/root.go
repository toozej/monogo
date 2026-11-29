// Package cmd defines the sports2messenger commands.
package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/nikoksr/notify"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/toozej/monogo/apps/sports2messenger/internal/config"
	"github.com/toozej/monogo/apps/sports2messenger/internal/delivery"
	"github.com/toozej/monogo/apps/sports2messenger/internal/monitor"
	"github.com/toozej/monogo/apps/sports2messenger/internal/sports"
	"github.com/toozej/monogo/pkg/avatar"
	"github.com/toozej/monogo/pkg/man"
	"github.com/toozej/monogo/pkg/version"
)

type runOptions struct {
	once, dryRun, pairIfNeeded bool
}

func newRootCommand() *cobra.Command {
	var options runOptions
	cmd := &cobra.Command{
		Use:           "sports2messenger",
		Short:         "Send sports scores and game updates to subscribed users",
		Args:          cobra.NoArgs,
		SilenceErrors: true,
		SilenceUsage:  true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := load(cmd)
			if err != nil {
				return err
			}
			if err := c.Prepare(); err != nil {
				return err
			}
			return run(cmd, c, options)
		},
	}
	cmd.PersistentFlags().String("config", "", "Path to the YAML configuration")
	cmd.PersistentFlags().String("state-dir", "", "Directory for alert state and the WhatsApp session")
	cmd.PersistentFlags().BoolVar(&options.pairIfNeeded, "pair-if-needed", false, "Link WhatsApp if needed and wait for sign-in before polling")
	cmd.Flags().String("api-url", "", "ESPN scoreboard API base URL")
	cmd.Flags().String("poll-interval", "", "Time between polls, for example 1m")
	cmd.Flags().String("endpoints", "", "Endpoint map in JSON or YAML")
	cmd.Flags().String("users", "", "User list in JSON or YAML")
	cmd.Flags().BoolVar(&options.once, "once", false, "Poll once and exit")
	cmd.Flags().BoolVar(&options.dryRun, "dry-run", false, "Print alerts without sending them or changing saved state")
	cmd.AddCommand(&cobra.Command{
		Use:   "pair-whatsapp",
		Short: "Link this host as a WhatsApp device",
		Args:  cobra.NoArgs,
		RunE:  pair,
	}, avatar.NewCommand("sports2messenger"), man.NewManCmd(), version.Command())
	return cmd
}

func load(cmd *cobra.Command) (config.Config, error) {
	flags := make(map[string]string)
	cmd.Flags().Visit(func(f *pflag.Flag) {
		flags[f.Name] = f.Value.String()
	})
	return config.Load(flags)
}

func pair(cmd *cobra.Command, _ []string) error {
	c, err := load(cmd)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(c.StateDir, 0700); err != nil {
		return err
	}
	whatsapp, err := delivery.OpenWhatsApp(cmd.Context(), c.StateDir)
	if err != nil {
		return err
	}
	defer func() { _ = whatsapp.Close() }()
	return whatsapp.Pair(cmd.Context(), cmd.OutOrStdout())
}

func run(cmd *cobra.Command, c config.Config, options runOptions) error {
	ctx := cmd.Context()
	client := &http.Client{Timeout: 15 * time.Second}
	senders := make(map[string]notify.Notifier)
	var whatsapp *delivery.WhatsApp
	defer func() {
		if whatsapp != nil {
			_ = whatsapp.Close()
		}
	}()
	var path string
	if !options.dryRun {
		if err := os.MkdirAll(c.StateDir, 0700); err != nil {
			return err
		}
		path = filepath.Join(c.StateDir, "alerts.json")
	}
	for _, u := range c.Users {
		for _, id := range u.Endpoints {
			if senders[id] != nil {
				continue
			}
			endpoint := c.Endpoints[id]
			if options.dryRun {
				senders[id] = preview(cmd.OutOrStdout(), id)
				continue
			}
			if endpoint.Type == "whatsapp" && whatsapp == nil {
				var err error
				whatsapp, err = delivery.OpenWhatsApp(ctx, c.StateDir)
				if err != nil {
					return fmt.Errorf("open WhatsApp session: %w", err)
				}
			}
			sender, err := delivery.New(endpoint, client, whatsapp)
			if err != nil {
				return fmt.Errorf("configure endpoint %q: %w", id, err)
			}
			senders[id] = sender
		}
	}
	m, err := monitor.New(&sports.ESPN{BaseURL: c.APIURL, Client: client}, c.Users, senders, path)
	if err != nil {
		return err
	}
	if options.pairIfNeeded && whatsapp != nil {
		if err := whatsapp.Pair(ctx, cmd.OutOrStdout()); err != nil {
			return fmt.Errorf("link WhatsApp: %w", err)
		}
	}
	return poll(ctx, m, c.Interval, options.once, cmd.ErrOrStderr())
}

func preview(out io.Writer, id string) delivery.Sender {
	return func(_ context.Context, subject, body string) error {
		_, err := fmt.Fprintf(out, "[%s] %s\n%s\n", id, subject, body)
		return err
	}
}

func poll(ctx context.Context, m *monitor.Monitor, interval time.Duration, once bool, output io.Writer) error {
	err := m.Start(ctx, time.Now().UTC(), version.Version)
	for {
		if once {
			return err
		}
		if ctx.Err() != nil {
			return nil
		}
		if err != nil {
			_, _ = fmt.Fprintln(output, err)
		}
		timer := time.NewTimer(interval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil
		case <-timer.C:
		}
		err = m.Poll(ctx, time.Now().UTC())
	}
}

func Execute() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := newRootCommand().ExecuteContext(ctx)
	stop()
	if err != nil && !errors.Is(err, context.Canceled) {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
