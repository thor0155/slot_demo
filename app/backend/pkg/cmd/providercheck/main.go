// Command providercheck is the conformance checker a game provider runs
// against the platform before its game is listed (pkg/providercheck,
// docs/13-provider-integration.md):
//
//	go run ./cmd/providercheck -provider acme -secret-file acme.key \
//	    -game acme-slots -callback-url https://acme.example/callbacks \
//	    -launch-token <from platformctl game test-launch>
//
// It exits 1 if a check failed.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"slotdemo/pkg/providercheck"
)

func main() {
	var cfg providercheck.Config
	var secretFile string
	flag.StringVar(&cfg.PlatformURL, "platform", "http://localhost:8087", "platform base URL")
	flag.StringVar(&cfg.Provider, "provider", "", "provider code (required)")
	flag.StringVar(&secretFile, "secret-file", "", "file holding the provider's API secret (required)")
	flag.StringVar(&cfg.Game, "game", "", "a game of the provider's to check")
	flag.StringVar(&cfg.CallbackURL, "callback-url", "", "the provider's balance callback endpoint, as reachable from here")
	flag.StringVar(&cfg.LaunchToken, "launch-token", "", "a test launch token for -game, for the money calls")
	flag.Parse()
	if cfg.Provider == "" || secretFile == "" {
		flag.Usage()
		os.Exit(2)
	}
	b, err := os.ReadFile(secretFile)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	cfg.Secret = strings.TrimSpace(string(b))

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	results := providercheck.Run(ctx, cfg)
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	for _, r := range results {
		fmt.Fprintf(w, "%s\t%s\t%s\n", r.Status, r.Name, r.Detail)
	}
	_ = w.Flush()
	if providercheck.Failed(results) {
		os.Exit(1)
	}
}
