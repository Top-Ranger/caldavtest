package report

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"caldavtest/assets"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

func newTestUI(t *testing.T, results *harness.Results) (*WebUI, *httptest.Server) {
	t.Helper()
	feats := &discovery.Features{DAVTokens: map[string]bool{"calendar-access": true}, HasCalendar: true}
	ui := NewWebUI("127.0.0.1:0", results, feats)
	srv := httptest.NewServer(ui.Handler())
	t.Cleanup(srv.Close)
	return ui, srv
}

func runDemoGroup(t *testing.T, results *harness.Results) {
	t.Helper()
	feats := &discovery.Features{DAVTokens: map[string]bool{"calendar-access": true}}
	r := harness.New(harness.Options{Features: feats, Parallel: 2, Results: results})
	mk := func(id string, delay time.Duration, fail bool) harness.Case {
		return harness.Case{ID: id, Group: "demo", Kind: harness.Positive, Run: func(ctx context.Context, tt *harness.T) error {
			time.Sleep(delay)
			if fail {
				tt.Errorf("boom %s", id)
			}
			return nil
		}}
	}
	r.Register(harness.Group{Name: "demo", Cases: []harness.Case{
		mk("a", 60*time.Millisecond, false),
		mk("b", 60*time.Millisecond, false),
		mk("c", 60*time.Millisecond, true),
		{ID: "d", Group: "demo", Requires: []string{"addressbook"}, Run: mk("d", 0, false).Run},
	}})
	r.Run(context.Background())
}

func get(t *testing.T, url string) (int, http.Header, string) {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read %s: %v", url, err)
	}
	return resp.StatusCode, resp.Header, string(body)
}

func TestWebUIIndexShowsStackedProgressBar(t *testing.T) {
	results := &harness.Results{}
	_, srv := newTestUI(t, results)
	runDemoGroup(t, results)

	status, _, body := get(t, srv.URL+"/")
	if status != 200 {
		t.Fatalf("status = %d", status)
	}
	for _, want := range []string{
		`class="bar"`,
		`seg pass`, `seg fail`, `seg skip`,
		`100% — 4/4 tests`,
		`2 passed, 1 failed, 1 skipped, 0 errors`,
		`elapsed`,
		`width:50%`, `width:25%`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("index HTML missing %q", want)
		}
	}
}

func TestWebUIIndexShowsCollapsibleFeatureDetails(t *testing.T) {
	results := &harness.Results{}
	ui, srv := newTestUI(t, results)
	ui.SetFeatures(&discovery.Features{
		DAVTokens:        map[string]bool{"calendar-access": true},
		HasCalendar:      true,
		CurrentPrincipal: `<script>alert("principal")</script>`,
	})

	status, _, body := get(t, srv.URL+"/")
	if status != http.StatusOK {
		t.Fatalf("GET / status = %d", status)
	}
	for _, want := range []string{
		`<details class="features"><summary><span>Discovered features</span>`,
		`<code id="features">calendar=true`,
		`<pre class="features-details" id="features-details">{`,
		`DAVTokens`,
		`calendar-access`,
		`HasCalendar`,
		`setText("features-details", data.features ? JSON.stringify(data.features, null, 2) : "discovery pending");`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("results page missing %q", want)
		}
	}
	if strings.Contains(body, `<details class="features" open`) {
		t.Error("feature details should be collapsed initially")
	}
	if strings.Contains(body, `<script>alert("principal")</script>`) {
		t.Error("feature details must escape HTML from discovery data")
	}
}

func TestFormatFeatureDetailsPending(t *testing.T) {
	if got := formatFeatureDetails(nil); got != "discovery pending" {
		t.Fatalf("formatFeatureDetails(nil) = %q", got)
	}
}

func TestWebUIIndexShowsLogoAndAttribution(t *testing.T) {
	results := &harness.Results{}
	_, srv := newTestUI(t, results)
	_, _, body := get(t, srv.URL+"/")
	for _, want := range []string{
		`<img src="/logo.svg"`,
		`https://reneefrench.blogspot.com/`,
		`https://creativecommons.org/licenses/by/4.0/`,
		`Renée French`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("index HTML missing %q", want)
		}
	}
}

func TestWebUILogoEndpoint(t *testing.T) {
	results := &harness.Results{}
	_, srv := newTestUI(t, results)
	status, hdr, body := get(t, srv.URL+"/logo.svg")
	if status != 200 {
		t.Fatalf("status = %d", status)
	}
	if ct := hdr.Get("Content-Type"); ct != "image/svg+xml" {
		t.Errorf("Content-Type = %q, want image/svg+xml", ct)
	}
	if body != string(assets.Logo()) {
		t.Error("logo body differs from embedded assets.Logo()")
	}
}

func TestWebUIResultsJSONHasProgress(t *testing.T) {
	results := &harness.Results{}
	_, srv := newTestUI(t, results)
	runDemoGroup(t, results)
	results.AddCleanupError(errors.New("cleanup boom"))

	status, _, body := get(t, srv.URL+"/results.json")
	if status != 200 {
		t.Fatalf("status = %d", status)
	}
	var doc struct {
		Progress struct {
			Total   int `json:"Total"`
			Done    int `json:"Done"`
			Percent int `json:"Percent"`
			Pass    int `json:"Pass"`
			Fail    int `json:"Fail"`
			Skip    int `json:"Skip"`
		} `json:"progress"`
		Results       []resultJSON `json:"results"`
		CleanupErrors []string     `json:"cleanupErrors"`
		Finished      bool         `json:"finished"`
	}
	if err := json.Unmarshal([]byte(body), &doc); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if doc.Progress.Total != 4 || doc.Progress.Done != 4 || doc.Progress.Percent != 100 {
		t.Errorf("progress = %+v, want Total=4 Done=4 Percent=100", doc.Progress)
	}
	if doc.Progress.Pass != 2 || doc.Progress.Fail != 1 || doc.Progress.Skip != 1 {
		t.Errorf("progress counts = %+v, want pass=2 fail=1 skip=1", doc.Progress)
	}
	if len(doc.Results) != 4 {
		t.Errorf("results len = %d, want 4", len(doc.Results))
	}
	if len(doc.CleanupErrors) != 1 || doc.CleanupErrors[0] != "cleanup boom" {
		t.Errorf("cleanup errors = %v, want cleanup boom", doc.CleanupErrors)
	}
	if doc.Finished {
		t.Error("finished = true during an active run")
	}
}

func TestWebUIConfigModeShowsForm(t *testing.T) {
	results := &harness.Results{}
	ch := make(chan *config.Config, 1)
	feats := &discovery.Features{}
	ui := NewWebUIWithConfig("127.0.0.1:0", results, feats, nil, ch)
	srv := httptest.NewServer(ui.Handler())
	t.Cleanup(srv.Close)

	if !ui.ConfigMode() {
		t.Fatal("expected config mode to be active")
	}
	status, _, body := get(t, srv.URL+"/")
	if status != 200 {
		t.Fatalf("status = %d", status)
	}
	for _, want := range []string{
		`configure run`,
		`name="server"`,
		`name="user"`,
		`name="pass"`,
		`name="netrc"`,
		`name="auth"`,
		`name="insecure"`,
		`name="req-timeout"`,
		`name="user2"`,
		`name="pass2"`,
		`name="user3"`,
		`name="pass3"`,
		`name="well-known"`,
		`name="files-home"`,
		`name="parallel"`,
		`name="timeout"`,
		`name="case-timeout"`,
		`name="seed"`,
		`name="report"`,
		`name="out"`,
		`name="log-file"`,
		`name="only"`,
		`name="except"`,
		`action="/config"`,
		`Start tests`,
		`name="viewport"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("config form missing %q", want)
		}
	}
}

func TestWebUIConfigPostSubmitsAndSwitchesMode(t *testing.T) {
	results := &harness.Results{}
	ch := make(chan *config.Config, 1)
	feats := &discovery.Features{}
	ui := NewWebUIWithConfig("127.0.0.1:0", results, feats, nil, ch)
	srv := httptest.NewServer(ui.Handler())
	t.Cleanup(srv.Close)

	form := "server=http://dav.example.com&user=alice&pass=secret&netrc=/tmp/test.netrc&auth=digest&insecure=1&parallel=4&timeout=10m&case-timeout=75s&req-timeout=15s&seed=9223372036854775807&report=junit&out=report.xml&log-file=run.log&well-known=1&user2=bob&pass2=secret2&user3=carol&pass3=secret3&files-home=/dav/files/alice&only=a,b&except=b,c"
	resp, err := http.Post(srv.URL+"/config", "application/x-www-form-urlencoded", strings.NewReader(form))
	if err != nil {
		t.Fatalf("POST /config: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("POST /config status = %d", resp.StatusCode)
	}

	select {
	case cfg := <-ch:
		if cfg.Client.Server != "http://dav.example.com" {
			t.Errorf("server = %q", cfg.Client.Server)
		}
		if cfg.Client.User != "alice" {
			t.Errorf("user = %q", cfg.Client.User)
		}
		if cfg.Client.Password != "secret" {
			t.Errorf("pass = %q", cfg.Client.Password)
		}
		if cfg.Client.Netrc != "/tmp/test.netrc" {
			t.Errorf("netrc = %q", cfg.Client.Netrc)
		}
		if !cfg.Client.Insecure {
			t.Error("insecure should be true")
		}
		if cfg.Client.Auth != "digest" {
			t.Errorf("auth = %q", cfg.Client.Auth)
		}
		if cfg.Parallel != 4 {
			t.Errorf("parallel = %d", cfg.Parallel)
		}
		if cfg.Timeout != 10*time.Minute {
			t.Errorf("timeout = %v", cfg.Timeout)
		}
		if cfg.CaseTimeout != 75*time.Second {
			t.Errorf("case-timeout = %v", cfg.CaseTimeout)
		}
		if cfg.Client.Timeout != 15*time.Second {
			t.Errorf("req-timeout = %v", cfg.Client.Timeout)
		}
		if cfg.Seed != 9223372036854775807 {
			t.Errorf("seed = %d", cfg.Seed)
		}
		if cfg.Report != "junit" {
			t.Errorf("report = %q", cfg.Report)
		}
		if cfg.Out != "report.xml" {
			t.Errorf("out = %q", cfg.Out)
		}
		if cfg.LogFile != "run.log" {
			t.Errorf("log-file = %q", cfg.LogFile)
		}
		if !cfg.Discovery.WellKnown {
			t.Error("well-known should be true")
		}
		if cfg.Discovery.FilesHome != "/dav/files/alice" {
			t.Errorf("files-home = %q", cfg.Discovery.FilesHome)
		}
		if cfg.Client.User2 != "bob" || cfg.Client.Password2 != "secret2" {
			t.Errorf("second user = %q/%q", cfg.Client.User2, cfg.Client.Password2)
		}
		if cfg.Client.User3 != "carol" || cfg.Client.Password3 != "secret3" {
			t.Errorf("third user = %q/%q", cfg.Client.User3, cfg.Client.Password3)
		}
		if cfg.Only != "a,b" || cfg.Except != "b,c" {
			t.Errorf("selection = only %q, except %q", cfg.Only, cfg.Except)
		}
		if !cfg.WebUI || cfg.WebUIAddr != "127.0.0.1:0" {
			t.Errorf("web UI config = %v %q", cfg.WebUI, cfg.WebUIAddr)
		}
	case <-time.After(time.Second):
		t.Fatal("config not received on channel")
	}

	if ui.ConfigMode() {
		t.Fatal("config mode should be off after POST")
	}

	_, _, body := get(t, srv.URL+"/")
	if !strings.Contains(body, "caldavtest results") {
		t.Error("index should show results after config submitted")
	}
}

func TestWebUIConfigPostValidatesRequired(t *testing.T) {
	results := &harness.Results{}
	ch := make(chan *config.Config, 1)
	feats := &discovery.Features{}
	ui := NewWebUIWithConfig("127.0.0.1:0", results, feats, nil, ch)
	srv := httptest.NewServer(ui.Handler())
	t.Cleanup(srv.Close)

	resp, err := http.Post(srv.URL+"/config", "application/x-www-form-urlencoded", strings.NewReader("user=alice"))
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 400 {
		t.Fatalf("expected 400 for missing server, got %d", resp.StatusCode)
	}
	select {
	case <-ch:
		t.Fatal("config should not be sent when validation fails")
	default:
	}
}

func TestWebUIIndexUpdatesInPlaceWithFiltersAndHiddenDetails(t *testing.T) {
	results := &harness.Results{}
	_, srv := newTestUI(t, results)
	runDemoGroup(t, results)

	status, _, body := get(t, srv.URL+"/")
	if status != http.StatusOK {
		t.Fatalf("GET / status = %d", status)
	}
	if strings.Contains(body, `http-equiv="refresh"`) {
		t.Fatal("results page must not reload itself")
	}
	for _, want := range []string{
		`id="results-app" data-finished="false"`,
		`id="status-filter"`,
		`<option value="FAIL">Failed</option>`,
		`data-status="FAIL"`,
		`<details class="case-detail"><summary>View details</summary><div class="detail-text">`,
		`boom c`,
		`fetch("/results.json"`,
		`if (!finished)`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("results page missing %q", want)
		}
	}
	if strings.Contains(body, `<details class="case-detail" open`) {
		t.Error("case details should be collapsed initially")
	}
}

func TestWebUIRunFinishedState(t *testing.T) {
	ui, srv := newTestUI(t, &harness.Results{})
	ui.SetRunFinished()

	status, header, body := get(t, srv.URL+"/results.json")
	if status != http.StatusOK {
		t.Fatalf("GET /results.json status = %d", status)
	}
	if cache := header.Get("Cache-Control"); cache != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", cache)
	}
	var doc struct {
		Finished     bool   `json:"finished"`
		FeaturesText string `json:"featuresText"`
	}
	if err := json.Unmarshal([]byte(body), &doc); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if !doc.Finished {
		t.Error("finished = false after SetRunFinished")
	}
	if !strings.Contains(doc.FeaturesText, "calendar=true") {
		t.Errorf("featuresText = %q", doc.FeaturesText)
	}

	_, _, index := get(t, srv.URL+"/")
	for _, want := range []string{`data-finished="true"`, `class="live finished" id="run-state">Finished</span>`} {
		if !strings.Contains(index, want) {
			t.Errorf("finished results page missing %q", want)
		}
	}
}
