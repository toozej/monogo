// Package main provides the entry point for the lego-stego application.
//
// The command package handles CLI flags and environment configuration.
package main

import cmd "github.com/toozej/monogo/apps/lego-stego/cmd/lego-stego"

// main is the entry point of the lego-stego application.
// It delegates execution to the cmd package which handles all
// command-line interface functionality.
func main() {
	cmd.Execute()
}
