package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/groups"
	"caldavtest/internal/harness"
	"caldavtest/internal/report"
)

func main() {
	os.Exit(run())
}

func isTerminal(f *os.File) bool {
	st, err := f.Stat()
	if err != nil {
		return false
	}
	return st.Mode()&os.ModeCharDevice != 0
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

	results := &harness.Results{}
	bar := report.NewBar(os.Stderr, isTerminal(os.Stderr), results.Total)
	runner := harness.New(harness.Options{
		Client:          cl,
		Features:        feats,
		Parallel:        cfg.Parallel,
		Timeout:         cfg.Timeout,
		Results:         results,
		OnResult:        bar.Add,
		Seed:            cfg.Seed,
		FixturePrefixes: feats.HomeSetPaths(),
	})

	var ui *report.WebUI
	if cfg.WebUI {
		ui = report.NewWebUI(cfg.WebUIAddr, results, feats)
		if err := ui.Start(); err != nil {
			fmt.Fprintln(os.Stderr, "webui:", err)
			return 2
		}
		fmt.Println("web UI (loopback only):", ui.URL())
	}

	groups.Register(runner)
	runner.Run(ctx)
	bar.Finish()

	if cfg.LogFile != "" {
		if err := report.WriteLogFile(cfg.LogFile, results, feats, cfg, cl.Log()); err != nil {
			fmt.Fprintln(os.Stderr, "log file:", err)
			return 2
		}
	}

	for _, r := range report.Reporters(cfg.Report, cfg.Out) {
		if err := r.Write(results, feats, cfg); err != nil {
			fmt.Fprintln(os.Stderr, "report:", err)
			return 2
		}
	}

	code := 0
	if results.HasFailures() {
		code = 1
	}

	if ui != nil {
		sigCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		fmt.Println("run finished; web UI stays up until Ctrl+C")
		<-sigCtx.Done()
		shutCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		ui.Shutdown(shutCtx)
	}
	return code
}
