package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"strings"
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

func splitTestIDs(value string) []string {
	if value == "" {
		return nil
	}
	ids := strings.Split(value, ",")
	for i := range ids {
		ids[i] = strings.TrimSpace(ids[i])
	}
	return ids
}

func run() int {
	cfg, err := config.Load(os.Args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, "config:", err)
		return 2
	}

	results := &harness.Results{}

	if cfg.ListTests {
		runner := harness.New(harness.Options{})
		groups.Register(runner)
		for _, g := range runner.Groups() {
			fmt.Printf("[%s]\n", g.Name)
			for _, c := range g.Cases {
				kind := "positive"
				if c.Kind == harness.Negative {
					kind = "negative"
				}
				fmt.Printf("  %s  (%s)\n", c.ID, kind)
			}
		}
		return 0
	}

	var ui *report.WebUI
	var configCh chan *config.Config

	if cfg.WebUI && !cfg.HasRequired() {
		configCh = make(chan *config.Config, 1)
		ui = report.NewWebUIWithConfig(cfg.WebUIAddr, results, nil, cfg, configCh)
		if err := ui.Start(); err != nil {
			fmt.Fprintln(os.Stderr, "webui:", err)
			return 2
		}
		fmt.Println("web UI (loopback only):", ui.URL())
		fmt.Println("configure the run in the browser, then tests will start automatically")
		cfg = <-configCh
	} else if cfg.WebUI {
		ui = report.NewWebUI(cfg.WebUIAddr, results, nil)
		if err := ui.Start(); err != nil {
			fmt.Fprintln(os.Stderr, "webui:", err)
			return 2
		}
		fmt.Println("web UI (loopback only):", ui.URL())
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

	if ui != nil && ui.ConfigMode() {
		ui.SetResultsMode()
	}

	var cl2 *client.Client
	if cfg.Client.HasSecondUser() {
		c2cfg := cfg.Client
		c2cfg.User = cfg.Client.User2
		c2cfg.Password = cfg.Client.Password2
		c2, err := client.New(c2cfg)
		if err != nil {
			fmt.Fprintln(os.Stderr, "client2:", err)
			return 2
		}
		probe, perr := c2.Do(ctx, client.Request{Method: "OPTIONS", Path: "/"})
		if perr == nil && probe.Status < 400 {
			cl2 = c2
			feats.HasSecondUser = true
		} else {
			fmt.Fprintln(os.Stderr, "warning: -user2 credentials rejected; multi-user tests will be skipped")
		}
	}

	var cl3 *client.Client
	if cfg.Client.HasThirdUser() {
		c3cfg := cfg.Client
		c3cfg.User = cfg.Client.User3
		c3cfg.Password = cfg.Client.Password3
		c3, err := client.New(c3cfg)
		if err != nil {
			fmt.Fprintln(os.Stderr, "client3:", err)
			return 2
		}
		probe, perr := c3.Do(ctx, client.Request{Method: "OPTIONS", Path: "/"})
		if perr == nil && probe.Status < 400 {
			cl3 = c3
			feats.HasThirdUser = true
		} else {
			fmt.Fprintln(os.Stderr, "warning: -user3 credentials rejected; multi-sharee tests will be skipped")
		}
	}

	bar := report.NewBar(os.Stderr, isTerminal(os.Stderr), results.Total)
	runner := harness.New(harness.Options{
		Client:          cl,
		Client2:         cl2,
		Client3:         cl3,
		Features:        feats,
		Parallel:        cfg.Parallel,
		Timeout:         cfg.Timeout,
		Results:         results,
		OnResult:        bar.Add,
		Seed:            cfg.Seed,
		Except:          splitTestIDs(cfg.Except),
		FixturePrefixes: feats.HomeSetPaths(),
	})

	if ui != nil {
		ui.SetFeatures(feats)
	}

	groups.Register(runner)

	if cfg.Only != "" {
		runner.RunSelected(ctx, splitTestIDs(cfg.Only))
	} else {
		runner.Run(ctx)
	}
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
