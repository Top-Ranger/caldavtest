package harness

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/discovery"
	"caldavtest/internal/fixtures"
)

type Kind int

const (
	Positive Kind = iota
	Negative
)

type Status string

const (
	StatusPass  Status = "PASS"
	StatusFail  Status = "FAIL"
	StatusSkip  Status = "SKIP"
	StatusError Status = "ERROR"
)

var ErrNotApplicable = errors.New("not applicable")

func NotApplicablef(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrNotApplicable, fmt.Sprintf(format, args...))
}

type Case struct {
	ID           string
	Group        string
	Kind         Kind
	Requires     []string
	RequiresFunc func(f *discovery.Features) bool
	SkipDetail   string
	Run          func(ctx context.Context, t *T) error
}

type T struct {
	Client     *client.Client
	Client2    *client.Client
	Client3    *client.Client
	Feats      *discovery.Features
	Fixtures   *fixtures.Run
	mu         sync.Mutex
	failures   []string
	notes      []string
	skipDetail string
}

func (t *T) Errorf(format string, args ...any) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.failures = append(t.failures, fmt.Sprintf(format, args...))
}

func (t *T) Notef(format string, args ...any) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.notes = append(t.notes, fmt.Sprintf(format, args...))
}

func (t *T) Skipf(format string, args ...any) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.skipDetail == "" {
		t.skipDetail = fmt.Sprintf(format, args...)
	}
}

func (t *T) failureDetails() []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]string, len(t.failures))
	copy(out, t.failures)
	return out
}

func (t *T) noteDetails() []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]string, len(t.notes))
	copy(out, t.notes)
	return out
}

func (t *T) skipReason() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.skipDetail
}

func (t *T) ExpectStatus(got, want int) {
	if got != want {
		t.Errorf("status: got %d, want %d", got, want)
	}
}

func (t *T) ExpectStatusIn(got int, want ...int) {
	for _, w := range want {
		if got == w {
			return
		}
	}
	t.Errorf("status: got %d, want one of %v", got, want)
}

func (t *T) ExpectHeader(hdr map[string][]string, name, wantSubstr string) {
	vals := hdr[http.CanonicalHeaderKey(name)]
	if len(vals) == 0 {
		vals = hdr[name]
	}
	if len(vals) == 0 {
		t.Errorf("header %s missing", name)
		return
	}
	for _, v := range vals {
		if strings.Contains(v, wantSubstr) {
			return
		}
	}
	t.Errorf("header %s = %v, want substring %q", name, vals, wantSubstr)
}

func (t *T) ExpectBodyContains(body []byte, substr string) {
	if !strings.Contains(string(body), substr) {
		t.Errorf("body missing %q", substr)
	}
}

func unfoldLines(s string) string {
	for _, fold := range []string{"\r\n ", "\r\n\t", "\n ", "\n\t"} {
		s = strings.ReplaceAll(s, fold, "")
	}
	return s
}

func normalizeWS(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func (t *T) ExpectBodyContainsFolded(body []byte, substr string) {
	if !strings.Contains(normalizeWS(unfoldLines(string(body))), normalizeWS(substr)) {
		t.Errorf("body missing %q (whitespace-normalized)", substr)
	}
}

func (t *T) ExpectHeaderPresent(hdr map[string][]string, name string) {
	if len(hdr[http.CanonicalHeaderKey(name)]) == 0 && len(hdr[name]) == 0 {
		t.Errorf("header %s missing", name)
	}
}

func (t *T) ExpectHeaderToken(hdr map[string][]string, name, token string) {
	vals := hdr[http.CanonicalHeaderKey(name)]
	if len(vals) == 0 {
		vals = hdr[name]
	}
	if len(vals) == 0 {
		t.Errorf("header %s missing", name)
		return
	}
	for _, v := range vals {
		for _, tok := range strings.Split(v, ",") {
			if strings.EqualFold(strings.TrimSpace(tok), token) {
				return
			}
		}
	}
	t.Errorf("header %s = %v, want token %q", name, vals, token)
}

func (t *T) ExpectMultistatus(resp *client.Response) *dav.Multistatus {
	if resp.Status != 207 {
		t.Errorf("status: got %d, want 207", resp.Status)
		return nil
	}
	ms, err := dav.ParseMultistatus(resp.Body)
	if err != nil {
		t.Errorf("parse multistatus: %v", err)
		return nil
	}
	return ms
}

func (t *T) ExpectHref(ms *dav.Multistatus, href string) {
	if ms == nil {
		return
	}
	if ms.Find(href) == nil {
		var have []string
		for _, r := range ms.Responses {
			have = append(have, r.Href)
		}
		t.Errorf("multistatus missing href %q (have %q)", href, have)
	}
}

func (t *T) ExpectResourcetype(ms *dav.Multistatus, hrefSuffix, rt string) {
	if ms == nil {
		return
	}
	resp := ms.FindHrefSuffix(hrefSuffix)
	if resp == nil {
		t.Errorf("multistatus missing href suffix %q", hrefSuffix)
		return
	}
	if p := resp.Prop(); !p.HasResourcetype(rt) {
		t.Errorf("href %q: resourcetype missing %q", hrefSuffix, rt)
	}
}

type Result struct {
	Case     Case
	Status   Status
	Detail   string
	Duration time.Duration
}

type Results struct {
	Items         []Result
	mu            sync.Mutex
	total         int
	onResult      func(Result)
	cleanupErrors []string
}

func (r *Results) add(res Result) {
	r.mu.Lock()
	r.Items = append(r.Items, res)
	cb := r.onResult
	r.mu.Unlock()
	if cb != nil {
		cb(res)
	}
}

func (r *Results) SetTotal(n int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.total = n
}

func (r *Results) Total() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.total
}

func (r *Results) SetOnResult(cb func(Result)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.onResult = cb
}

func (r *Results) Snapshot() []Result {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]Result, len(r.Items))
	copy(out, r.Items)
	return out
}

func (r *Results) AddCleanupError(err error) {
	if err == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.cleanupErrors = append(r.cleanupErrors, err.Error())
}

func (r *Results) CleanupErrors() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]string, len(r.cleanupErrors))
	copy(out, r.cleanupErrors)
	return out
}

func (r *Results) HasFailures() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.cleanupErrors) != 0 {
		return true
	}
	for _, it := range r.Items {
		if it.Status == StatusFail || it.Status == StatusError {
			return true
		}
	}
	return false
}

type Options struct {
	Client          *client.Client
	Client2         *client.Client
	Client3         *client.Client
	Features        *discovery.Features
	Parallel        int
	Timeout         time.Duration
	CaseTimeout     time.Duration
	Results         *Results
	OnResult        func(Result)
	Seed            int64
	Except          []string
	FixturePrefixes []string
	FixtureTargets  []fixtures.Target
}

type Runner struct {
	opts   Options
	groups []Group
}

type Group struct {
	Name  string
	Cases []Case
}

func New(opts Options) *Runner {
	return &Runner{opts: opts}
}

func (r *Runner) Register(g Group) {
	r.groups = append(r.groups, g)
}

func (r *Runner) Groups() []Group {
	out := make([]Group, len(r.groups))
	copy(out, r.groups)
	return out
}

func (r *Runner) RunSelected(ctx context.Context, ids []string) *Results {
	want := make(map[string]bool, len(ids))
	for _, id := range ids {
		want[id] = true
	}
	filtered := make([]Group, 0, len(r.groups))
	for _, g := range r.groups {
		var cases []Case
		for _, c := range g.Cases {
			if want[c.ID] {
				cases = append(cases, c)
			}
		}
		if len(cases) > 0 {
			filtered = append(filtered, Group{Name: g.Name, Cases: cases})
		}
	}
	saved := r.groups
	r.groups = filtered
	defer func() { r.groups = saved }()
	return r.Run(ctx)
}

func (r *Runner) Run(ctx context.Context) *Results {
	if r.opts.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, r.opts.Timeout)
		defer cancel()
	}
	results := r.opts.Results
	if results == nil {
		results = &Results{}
	}
	results.SetOnResult(r.opts.OnResult)
	if len(r.opts.FixtureTargets) != 0 {
		discovered := fixtures.NewDiscoveredCleanup(ctx, r.opts.FixtureTargets)
		defer func() {
			for _, err := range RunCleanup(ctx, "discovered fixture reconciliation", 2*time.Minute, discovered.Cleanup) {
				results.AddCleanupError(err)
			}
		}()
	}
	excluded := make(map[string]bool, len(r.opts.Except))
	for _, id := range r.opts.Except {
		excluded[id] = true
	}
	total := 0
	for _, g := range r.groups {
		for _, c := range g.Cases {
			if !excluded[c.ID] {
				total++
			}
		}
	}
	results.SetTotal(total)
	parallel := r.opts.Parallel
	if parallel < 1 {
		parallel = 1
	}
	sem := make(chan struct{}, parallel)
	var wg sync.WaitGroup
	for _, g := range r.groups {
		for _, c := range g.Cases {
			if excluded[c.ID] {
				continue
			}
			if !r.opts.Features.Requires(c.Requires...) ||
				(c.RequiresFunc != nil && !c.RequiresFunc(r.opts.Features)) {
				detail := c.SkipDetail
				if detail == "" {
					detail = "not advertised"
				}
				results.add(Result{Case: c, Status: StatusSkip, Detail: detail})
				continue
			}
			wg.Add(1)
			go func(c Case) {
				defer wg.Done()
				select {
				case sem <- struct{}{}:
					defer func() { <-sem }()
					results.add(r.runCase(ctx, c))
				case <-ctx.Done():
					results.add(Result{Case: c, Status: StatusError, Detail: fmt.Sprintf("case canceled before start: %v", ctx.Err())})
				}
			}(c)
		}
	}
	wg.Wait()
	return results
}

type caseOutcome struct {
	err       error
	recovered any
}

func (r *Runner) runCase(ctx context.Context, c Case) (res Result) {
	res.Case = c
	start := time.Now()
	if err := ctx.Err(); err != nil {
		res.Status = StatusError
		res.Detail = err.Error()
		res.Duration = time.Since(start)
		return res
	}
	defer func() {
		if rec := recover(); rec != nil {
			if e, ok := rec.(error); ok && errors.Is(e, fixtures.ErrUnsupported) {
				res.Status = StatusSkip
				res.Detail = "server refuses fixture: " + e.Error()
			} else {
				res.Status = StatusError
				res.Detail = fmt.Sprintf("panic: %v", rec)
			}
		}
		res.Duration = time.Since(start)
	}()
	t := &T{Client: r.opts.Client, Client2: r.opts.Client2, Client3: r.opts.Client3, Feats: r.opts.Features}
	defer func() {
		noteDetails := t.noteDetails()
		if len(noteDetails) == 0 {
			return
		}
		notes := "notes: " + strings.Join(noteDetails, "; ")
		if res.Detail == "" {
			res.Detail = notes
		} else {
			res.Detail += "; " + notes
		}
	}()
	if r.opts.FixturePrefixes != nil {
		fx := fixtures.NewRun(r.opts.Client, r.opts.Seed, r.opts.FixturePrefixes)
		t.Fixtures = fx
		defer func() {
			cerrs := RunCleanup(ctx, "case "+c.ID+" fixture cleanup", 15*time.Second, fx.Cleanup)
			if len(cerrs) > 0 {
				if res.Status == StatusPass {
					res.Status = StatusError
				}
				res.Detail += fmt.Sprintf("; teardown: %v", cerrs)
			}
		}()
	}
	caseCtx := ctx
	cancel := func() {}
	if r.opts.CaseTimeout > 0 {
		caseCtx, cancel = context.WithTimeout(ctx, r.opts.CaseTimeout)
	}
	defer cancel()
	done := make(chan caseOutcome, 1)
	go func() {
		outcome := caseOutcome{}
		defer func() {
			outcome.recovered = recover()
			done <- outcome
		}()
		outcome.err = c.Run(caseCtx, t)
	}()
	var outcome caseOutcome
	timedOut := false
	select {
	case outcome = <-done:
		if caseCtx.Err() != nil {
			timedOut = true
			outcome.err = caseCtx.Err()
		}
	case <-caseCtx.Done():
		timedOut = true
		outcome.err = caseCtx.Err()
	}
	if timedOut {
		res.Status = StatusError
		if ctx.Err() != nil {
			res.Detail = fmt.Sprintf("case canceled before completion: %v; case goroutine may still be unwinding and fixtures may be left behind", outcome.err)
		} else {
			res.Detail = fmt.Sprintf("case exceeded per-case timeout %s: %v; case goroutine may still be unwinding and fixtures may be left behind", r.opts.CaseTimeout, outcome.err)
		}
		if failures := t.failureDetails(); len(failures) > 0 {
			res.Detail += fmt.Sprintf("; %d assertion(s) before timeout: %v", len(failures), failures)
		}
		return res
	}
	if outcome.recovered != nil {
		if err, ok := outcome.recovered.(error); ok && errors.Is(err, fixtures.ErrUnsupported) {
			res.Status = StatusSkip
			res.Detail = "server refuses fixture: " + err.Error()
		} else {
			res.Status = StatusError
			res.Detail = fmt.Sprintf("panic: %v", outcome.recovered)
		}
		return res
	}
	runErr := outcome.err
	failures := t.failureDetails()
	if len(failures) > 0 {
		res.Status = StatusFail
		res.Detail = fmt.Sprintf("%d assertion(s) failed: %v", len(failures), failures)
		if runErr != nil {
			res.Detail += fmt.Sprintf("; case error: %v", runErr)
		}
		return res
	}
	if skipDetail := t.skipReason(); skipDetail != "" {
		res.Status = StatusSkip
		res.Detail = skipDetail
		if runErr != nil {
			res.Detail += fmt.Sprintf("; case error: %v", runErr)
		}
		return res
	}
	if runErr != nil {
		if errors.Is(runErr, ErrNotApplicable) {
			res.Status = StatusSkip
			res.Detail = runErr.Error()
			return res
		}
		if errors.Is(runErr, fixtures.ErrUnsupported) {
			res.Status = StatusSkip
			res.Detail = "server refuses fixture: " + runErr.Error()
			return res
		}
		res.Status = StatusError
		res.Detail = runErr.Error()
		return res
	}
	res.Status = StatusPass
	return res
}
