// Package main starts sports2messenger.
package main

import (
	"net/http"
	"time"

	cmd "github.com/toozej/monogo/apps/sports2messenger/cmd/sports2messenger"
)

func main() {
	// Some notify adapters use http.DefaultClient internally.
	http.DefaultClient.Timeout = 15 * time.Second
	cmd.Execute()
}
