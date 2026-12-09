package main

import (
	"context"
	"fmt"
	"os"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
	"caldavtest/internal/report"
)

func main() {
	os.Exit(run())
}

func run() int {
	cfg, err := config.Load(os.Args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, "config:", err)
		return 2
	}

	cl, err := client.New(cfg.Client)
	if err != nil {
		fmt.Fprintln(os.Stderr, "client:", err)
		return 2
	}

	ctx := context.Background()
	feats, err := discovery.Discover(ctx, cl, cfg.Discovery)
	if err != nil {
		fmt.Fprintln(os.Stderr, "discovery:", err)
		return 2
	}

	runner := harness.New(harness.Options{
		Client:   cl,
		Features: feats,
		Parallel: cfg.Parallel,
		Timeout:  cfg.Timeout,
	})
	results := runner.Run(ctx)

	reporters := report.Reporters(cfg.Report, cfg.Out)
	for _, r := range reporters {
		if err := r.Write(results, feats, cfg); err != nil {
			fmt.Fprintln(os.Stderr, "report:", err)
			return 2
		}
	}

	if results.HasFailures() {
		return 1
	}
	return 0
}
