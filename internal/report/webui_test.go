package report

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"caldavtest/assets"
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
		Results []resultJSON `json:"results"`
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
}
