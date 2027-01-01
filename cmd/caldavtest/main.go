package main

import (
	"context"
	"encoding/xml"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/dav"
	"caldavtest/internal/discovery"
	"caldavtest/internal/fixtures"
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

type schedulingBaseline struct {
	fixtures *fixtures.Run
	inbox    string
}

func ensureSchedulingBaseline(ctx context.Context, cl *client.Client, features *discovery.Features, seed int64) (*schedulingBaseline, error) {
	if len(features.CalendarCollections) != 0 || features.CalendarHome == "" || features.ScheduleInboxURL == "" {
		return nil, nil
	}
	allowed := append(features.HomeSetPaths(), features.CalendarHome, features.ScheduleInboxURL)
	fx := fixtures.NewRun(cl, seed, allowed)
	path := strings.TrimPrefix(fixtures.JoinPath(features.CalendarHome, fx.Path("scheduling-baseline")), "/")
	if err := fx.MKCALENDAR(ctx, path, "caldavtest scheduling baseline", "VEVENT", "VTODO", "VJOURNAL", "VFREEBUSY"); err != nil {
		return nil, err
	}
	baseline := &schedulingBaseline{fixtures: fx, inbox: features.ScheduleInboxURL}
	var href strings.Builder
	_ = xml.EscapeText(&href, []byte("/"+path+"/"))
	property := `<C:schedule-default-calendar-URL xmlns:C="urn:ietf:params:xml:ns:caldav" xmlns:D="DAV:"><D:href>` + href.String() + `</D:href></C:schedule-default-calendar-URL>`
	resp, err := fx.Request(ctx, "PROPPATCH", baseline.inbox, dav.PropPatchSetBody(property), nil)
	if err == nil && resp.Status != 207 {
		err = fmt.Errorf("set scheduling baseline default calendar: status %d", resp.Status)
	}
	if err != nil {
		if cleanupErrs := harness.RunCleanup(ctx, "scheduling baseline setup cleanup", 15*time.Second, fx.Cleanup); len(cleanupErrs) != 0 {
			err = fmt.Errorf("%w; cleanup: %v", err, cleanupErrs)
		}
		return nil, err
	}
	return baseline, nil
}

func (b *schedulingBaseline) Cleanup(ctx context.Context) []error {
	var errs []error
	resp, err := b.fixtures.Request(ctx, "PROPPATCH", b.inbox, dav.PropPatchRemoveBody(`<C:schedule-default-calendar-URL xmlns:C="urn:ietf:params:xml:ns:caldav"/>`), nil)
	if err != nil {
		errs = append(errs, fmt.Errorf("remove scheduling baseline default calendar: %w", err))
	} else if resp.Status != 207 && resp.Status != 404 {
		errs = append(errs, fmt.Errorf("remove scheduling baseline default calendar: status %d", resp.Status))
	}
	return append(errs, b.fixtures.Cleanup(ctx)...)
}

func newFixtureTarget(cl *client.Client, features *discovery.Features) fixtures.Target {
	prefixes := make([]string, 0, len(features.CalendarHomeSet)+len(features.AddressbookHomeSet)+6)
	prefixes = append(prefixes, features.CalendarHomeSet...)
	prefixes = append(prefixes, features.AddressbookHomeSet...)
	prefixes = append(prefixes, features.CalendarHome, features.AddressbookHome, features.PlainHome, features.GenericHome, features.ScheduleInboxURL, features.ScheduleOutboxURL)
	return fixtures.Target{Client: cl, Prefixes: prefixes}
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

func run() (retCode int) {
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

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	feats, err := discovery.Discover(ctx, cl, cfg.Discovery)
	if err != nil {
		fmt.Fprintln(os.Stderr, "discovery:", err)
		return 2
	}

	if ui != nil && ui.ConfigMode() {
		ui.SetResultsMode()
	}

	fixtureTargets := []fixtures.Target{newFixtureTarget(cl, feats)}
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

	var baselines []*schedulingBaseline
	cleanupBaselines := func() []error {
		var errs []error
		for index := len(baselines) - 1; index >= 0; index-- {
			baseline := baselines[index]
			for _, err := range harness.RunCleanup(ctx, "scheduling baseline cleanup", 30*time.Second, baseline.Cleanup) {
				errs = append(errs, fmt.Errorf("scheduling baseline cleanup: %w", err))
			}
		}
		baselines = nil
		return errs
	}
	defer func() {
		errs := cleanupBaselines()
		for _, err := range errs {
			fmt.Fprintln(os.Stderr, err)
		}
		if len(errs) != 0 && retCode == 0 {
			retCode = 2
		}
	}()
	addBaseline := func(cl *client.Client, features *discovery.Features) {
		baseline, err := ensureSchedulingBaseline(ctx, cl, features, cfg.Seed)
		if err != nil {
			fmt.Fprintln(os.Stderr, "scheduling baseline for", cl.User()+":", err)
			return
		}
		if baseline != nil {
			baselines = append(baselines, baseline)
		}
	}
	addBaseline(cl, feats)
	for _, additional := range []*client.Client{cl2, cl3} {
		if additional == nil {
			continue
		}
		features, err := discovery.Discover(ctx, additional, cfg.Discovery)
		if err != nil {
			fmt.Fprintln(os.Stderr, "scheduling baseline discovery for", additional.User()+":", err)
			continue
		}
		fixtureTargets = append(fixtureTargets, newFixtureTarget(additional, features))
		addBaseline(additional, features)
	}

	bar := report.NewBar(os.Stderr, isTerminal(os.Stderr), results.Total)
	runner := harness.New(harness.Options{
		Client:          cl,
		Client2:         cl2,
		Client3:         cl3,
		Features:        feats,
		Parallel:        cfg.Parallel,
		Timeout:         cfg.Timeout,
		CaseTimeout:     cfg.CaseTimeout,
		Results:         results,
		OnResult:        bar.Add,
		Seed:            cfg.Seed,
		Except:          splitTestIDs(cfg.Except),
		FixturePrefixes: feats.HomeSetPaths(),
		FixtureTargets:  fixtureTargets,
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
	for _, err := range cleanupBaselines() {
		results.AddCleanupError(err)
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
		ui.SetRunFinished()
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
