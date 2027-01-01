package harness

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"caldavtest/internal/discovery"
	"caldavtest/internal/fixtures"
)

func testFeatures() *discovery.Features {
	return &discovery.Features{
		DAVTokens: map[string]bool{"calendar-access": true},
		Allow:     map[string]bool{},
	}
}

func TestRunCaseCanceledContextDoesNotRunCase(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	called := false
	runner := New(Options{Features: testFeatures()})
	result := runner.runCase(ctx, Case{ID: "canceled", Run: func(context.Context, *T) error {
		called = true
		return nil
	}})
	if called {
		t.Fatal("case ran with an already-canceled context")
	}
	if result.Status != StatusError || !strings.Contains(result.Detail, context.Canceled.Error()) {
		t.Fatalf("result = %+v, want context cancellation error", result)
	}
}

func TestRunStatusesAndGating(t *testing.T) {
	results := &Results{}
	var mu sync.Mutex
	var got []Result
	r := New(Options{
		Features: testFeatures(),
		Parallel: 2,
		Results:  results,
		OnResult: func(res Result) {
			mu.Lock()
			defer mu.Unlock()
			got = append(got, res)
		},
	})
	mk := func(id string, delay time.Duration, fail bool) Case {
		return Case{ID: id, Group: "demo", Kind: Positive, Run: func(ctx context.Context, tt *T) error {
			time.Sleep(delay)
			if fail {
				tt.Errorf("expected failure in %s", id)
			}
			return nil
		}}
	}
	r.Register(Group{Name: "demo", Cases: []Case{
		mk("a", 20*time.Millisecond, false),
		mk("b", 10*time.Millisecond, false),
		mk("c", 15*time.Millisecond, true),
		{ID: "d", Group: "demo", Kind: Positive, Requires: []string{"addressbook"}, Run: mk("d", 0, false).Run},
	}})
	r.Run(context.Background())

	if results.Total() != 4 {
		t.Fatalf("Total = %d, want 4", results.Total())
	}
	if len(results.Snapshot()) != 4 {
		t.Fatalf("items = %d, want 4", len(results.Snapshot()))
	}
	if len(got) != 4 {
		t.Fatalf("OnResult called %d times, want 4", len(got))
	}
	if !results.HasFailures() {
		t.Fatal("HasFailures = false, want true (case c fails)")
	}
	byID := map[string]Status{}
	for _, res := range results.Snapshot() {
		byID[res.Case.ID] = res.Status
	}
	want := map[string]Status{"a": StatusPass, "b": StatusPass, "c": StatusFail, "d": StatusSkip}
	for id, w := range want {
		if byID[id] != w {
			t.Errorf("case %s status = %s, want %s", id, byID[id], w)
		}
	}
}

func TestRunErrorAndPanic(t *testing.T) {
	results := &Results{}
	r := New(Options{Features: testFeatures(), Parallel: 1, Results: results})
	r.Register(Group{Name: "g", Cases: []Case{
		{ID: "err", Group: "g", Run: func(ctx context.Context, tt *T) error {
			return errors.New("transport exploded")
		}},
		{ID: "panic", Group: "g", Run: func(ctx context.Context, tt *T) error {
			panic("kaboom")
		}},
	}})
	r.Run(context.Background())
	byID := map[string]Result{}
	for _, res := range results.Snapshot() {
		byID[res.Case.ID] = res
	}
	if byID["err"].Status != StatusError {
		t.Errorf("err case status = %s, want ERROR", byID["err"].Status)
	}
	if byID["panic"].Status != StatusError {
		t.Errorf("panic case status = %s, want ERROR", byID["panic"].Status)
	}
	if byID["panic"].Detail == "" {
		t.Error("panic case detail is empty")
	}
	if !results.HasFailures() {
		t.Fatal("HasFailures = false, want true")
	}
}

func TestRunNotApplicableSkips(t *testing.T) {
	results := &Results{}
	r := New(Options{Features: testFeatures(), Results: results})
	r.Register(Group{Name: "g", Cases: []Case{{ID: "skip", Group: "g", Run: func(ctx context.Context, tt *T) error {
		tt.Notef("anonymous probe completed")
		return NotApplicablef("Digest authentication is not offered")
	}}}})
	r.Run(context.Background())
	items := results.Snapshot()
	if len(items) != 1 || items[0].Status != StatusSkip {
		t.Fatalf("result = %+v, want SKIP", items)
	}
	if items[0].Detail != "not applicable: Digest authentication is not offered; notes: anonymous probe completed" {
		t.Fatalf("detail = %q", items[0].Detail)
	}
	if results.HasFailures() {
		t.Fatal("HasFailures = true, want false")
	}
}

func TestRunRecordedSkipPrecedence(t *testing.T) {
	for _, probe := range []struct {
		name       string
		assertion  bool
		err        error
		want       Status
		wantDetail string
	}{
		{name: "skip", want: StatusSkip, wantDetail: "optional dead properties refused"},
		{name: "assertion wins", assertion: true, want: StatusFail, wantDetail: "recorded assertion"},
		{name: "skip precedes setup error", err: errors.New("setup stopped"), want: StatusSkip, wantDetail: "setup stopped"},
	} {
		t.Run(probe.name, func(t *testing.T) {
			results := &Results{}
			r := New(Options{Features: testFeatures(), Results: results})
			r.Register(Group{Name: "g", Cases: []Case{{ID: "case", Group: "g", Run: func(ctx context.Context, tt *T) error {
				tt.Skipf("optional dead properties refused")
				tt.Skipf("a later reduced profile")
				if probe.assertion {
					tt.Errorf("recorded assertion")
				}
				return probe.err
			}}}})
			r.Run(context.Background())
			items := results.Snapshot()
			if len(items) != 1 || items[0].Status != probe.want {
				t.Fatalf("result = %+v, want %s", items, probe.want)
			}
			if !strings.Contains(items[0].Detail, probe.wantDetail) {
				t.Fatalf("detail = %q, want substring %q", items[0].Detail, probe.wantDetail)
			}
			if probe.want == StatusSkip && strings.Contains(items[0].Detail, "later reduced") {
				t.Fatalf("detail = %q, want only the first skip reason", items[0].Detail)
			}
		})
	}
}

func TestRunFailurePrecedesCaseError(t *testing.T) {
	for _, probe := range []struct {
		name string
		err  error
	}{
		{name: "unsupported", err: fixtures.ErrUnsupported},
		{name: "not applicable", err: NotApplicablef("probe unavailable")},
		{name: "ordinary error", err: errors.New("case failed")},
	} {
		t.Run(probe.name, func(t *testing.T) {
			results := &Results{}
			r := New(Options{Features: testFeatures(), Results: results})
			r.Register(Group{Name: "g", Cases: []Case{{ID: "failure", Group: "g", Run: func(ctx context.Context, tt *T) error {
				tt.Errorf("recorded assertion")
				return probe.err
			}}}})
			r.Run(context.Background())
			items := results.Snapshot()
			if len(items) != 1 || items[0].Status != StatusFail {
				t.Fatalf("result = %+v, want FAIL", items)
			}
			if !strings.Contains(items[0].Detail, "recorded assertion") || !strings.Contains(items[0].Detail, probe.err.Error()) {
				t.Fatalf("detail = %q, want assertion and case error", items[0].Detail)
			}
		})
	}
}

func TestRequiresFuncGating(t *testing.T) {
	results := &Results{}
	feats := testFeatures()
	feats.ScheduleInboxURL = "/dav/alice/inbox/"
	r := New(Options{Features: feats, Results: results})
	r.Register(Group{Name: "g", Cases: []Case{
		{
			ID: "sched", Group: "g",
			RequiresFunc: func(f *discovery.Features) bool { return f.ScheduleInboxURL != "" },
			Run:          func(ctx context.Context, tt *T) error { return nil },
		},
		{
			ID: "nosched", Group: "g",
			RequiresFunc: func(f *discovery.Features) bool { return f.ScheduleInboxURL == "" },
			SkipDetail:   "schedule inbox unavailable",
			Run:          func(ctx context.Context, tt *T) error { return nil },
		},
	}})
	r.Run(context.Background())
	byID := map[string]Status{}
	for _, res := range results.Snapshot() {
		byID[res.Case.ID] = res.Status
	}
	if byID["sched"] != StatusPass {
		t.Errorf("sched = %s, want PASS", byID["sched"])
	}
	if byID["nosched"] != StatusSkip {
		t.Errorf("nosched = %s, want SKIP", byID["nosched"])
	}
	for _, res := range results.Snapshot() {
		if res.Case.ID == "nosched" && res.Detail != "schedule inbox unavailable" {
			t.Errorf("nosched detail = %q", res.Detail)
		}
	}
}

func TestNoFailuresWhenAllPass(t *testing.T) {
	results := &Results{}
	r := New(Options{Features: testFeatures(), Results: results})
	r.Register(Group{Name: "g", Cases: []Case{
		{ID: "ok", Group: "g", Run: func(ctx context.Context, tt *T) error {
			tt.Notef("actual status %d", 403)
			return nil
		}},
	}})
	r.Run(context.Background())
	if results.HasFailures() {
		t.Fatal("HasFailures = true, want false")
	}
	items := results.Snapshot()
	if len(items) != 1 || items[0].Detail != "notes: actual status 403" {
		t.Fatalf("notes not preserved: %+v", items)
	}
}

func TestExceptSelection(t *testing.T) {
	probes := []struct {
		name   string
		only   []string
		except []string
		want   []string
	}{
		{name: "no filters", want: []string{"a", "b", "c", "d"}},
		{name: "only", only: []string{"a", "c"}, want: []string{"a", "c"}},
		{name: "except", except: []string{"b", "d"}, want: []string{"a", "c"}},
		{name: "only and except", only: []string{"a", "b", "c"}, except: []string{"b"}, want: []string{"a", "c"}},
		{name: "except wins", only: []string{"a", "b"}, except: []string{"a", "b"}},
	}
	for _, probe := range probes {
		t.Run(probe.name, func(t *testing.T) {
			results := &Results{}
			r := New(Options{Features: testFeatures(), Results: results, Except: probe.except})
			run := func(ctx context.Context, tt *T) error { return nil }
			r.Register(Group{Name: "one", Cases: []Case{
				{ID: "a", Group: "one", Run: run},
				{ID: "b", Group: "one", Run: run},
			}})
			r.Register(Group{Name: "two", Cases: []Case{
				{ID: "c", Group: "two", Run: run},
				{ID: "d", Group: "two", Run: run},
			}})
			if probe.only == nil {
				r.Run(context.Background())
			} else {
				r.RunSelected(context.Background(), probe.only)
			}
			items := results.Snapshot()
			got := make(map[string]bool, len(items))
			for _, item := range items {
				got[item.Case.ID] = true
			}
			if len(items) != len(probe.want) || results.Total() != len(probe.want) {
				t.Fatalf("got %d results and total %d, want %d: %+v", len(items), results.Total(), len(probe.want), items)
			}
			for _, id := range probe.want {
				if !got[id] {
					t.Errorf("case %s did not run; got %v", id, got)
				}
			}
		})
	}
}

func TestExpectBodyContainsFoldedUnfoldsContentLines(t *testing.T) {
	tt := &T{}
	tt.ExpectBodyContainsFolded([]byte("PHOTO:AAAA\r\n BBBB\r\nEND:VCARD\r\n"), "PHOTO:AAAABBBB")
	if len(tt.failures) != 0 {
		t.Errorf("folded line not matched: %v", tt.failures)
	}
	tt = &T{}
	tt.ExpectBodyContainsFolded([]byte("SUMMARY:a\r\nEND:VEVENT\r\n"), "SUMMARY:aEND")
	if len(tt.failures) == 0 {
		t.Error("unfolded lines wrongly joined")
	}
}
