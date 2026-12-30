package checkrunner

import (
	"context"
	"fmt"
	"os"
	"time"

	"log/slog"

	"github.com/toozej/monogo/apps/go-sort-out-gh-actions/internal/config"
	"github.com/toozej/monogo/apps/go-sort-out-gh-actions/internal/github"
	"github.com/toozej/monogo/apps/go-sort-out-gh-actions/internal/issue"
	"github.com/toozej/monogo/apps/go-sort-out-gh-actions/internal/notification"
	"github.com/toozej/monogo/apps/go-sort-out-gh-actions/internal/output"
	"github.com/toozej/monogo/apps/go-sort-out-gh-actions/internal/workflow"
)

func NewRunContext(token string, conf config.Config, initNotifier, initIssueCreator bool, outputFormat output.Format, csvCfg *output.CSVConfig, noCache, refreshCache bool, cacheTTL time.Duration) *RunContext {
	ctx := context.Background()
	workDir, err := os.Getwd()
	if err != nil {
		slog.Error(fmt.Sprintf("Failed to get working directory: %v", err))
		os.Exit(1)
	}

	parser := workflow.NewParser()

	cacheEnabled := !noCache
	ghClient := github.NewClient(token, github.WithCache(cacheEnabled, refreshCache, cacheTTL))

	rc := &RunContext{
		Ctx:          ctx,
		WorkDir:      workDir,
		Parser:       parser,
		GHClient:     ghClient,
		OutputWriter: output.NewWriterWithOptionalCSV(outputFormat, csvCfg),
	}

	if initNotifier {
		manager, nerr := notification.NewNotificationManager(conf.Notification)
		if nerr != nil {
			slog.Error(fmt.Sprintf("Failed to initialize notification manager: %v", nerr))
			os.Exit(1)
		}
		rc.Notifier = manager
	}

	if initIssueCreator {
		rc.IssueCreator = issue.NewIssueCreator(token)
	}

	return rc
}

// Close flushes any persistent caches and releases resources.
func (rc *RunContext) Close() error {
	if rc.GHClient != nil {
		return rc.GHClient.Close()
	}
	return nil
}
