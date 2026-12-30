// Package main provides the entry point for the gphotos-lister application.
//
// The command package handles CLI flags and environment configuration.
package main

import cmd "github.com/toozej/monogo/apps/gphotos-lister/cmd/gphotos-lister"

// main is the entry point of the gphotos-lister application.
// It delegates execution to the cmd package which handles all
// command-line interface functionality.
func main() {
	cmd.Execute()
}
