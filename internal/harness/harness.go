package harness

import (
	"context"
	"fmt"
	"sync"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/discovery"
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

type Case struct {
	ID       string
	Group    string
	Kind     Kind
	Requires []string
	Run      func(ctx context.Context, t *T) error
}

type T struct {
	Client   *client.Client
	Feats    *discovery.Features
	failures []string
}

func (t *T) Errorf(format string, args ...any) {
	t.failures = append(t.failures, fmt.Sprintf(format, args...))
}

func (t *T) ExpectStatus(got, want int) {
	if got != want {
		t.Errorf("status: got %d, want %d", got, want)
	}
}

type Result struct {
	Case     Case
	Status   Status
	Detail   string
	Duration time.Duration
}

type Results struct {
	Items    []Result
	mu       sync.Mutex
	total    int
	onResult func(Result)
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

func (r *Results) HasFailures() bool {
	for _, it := range r.Items {
		if it.Status == StatusFail || it.Status == StatusError {
			return true
		}
	}
	return false
}

type Options struct {
	Client   *client.Client
	Features *discovery.Features
	Parallel int
	Timeout  time.Duration
	Results  *Results
	OnResult func(Result)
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
	total := 0
	for _, g := range r.groups {
		total += len(g.Cases)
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
			if !r.opts.Features.Requires(c.Requires...) {
				results.add(Result{Case: c, Status: StatusSkip, Detail: "not advertised"})
				continue
			}
			wg.Add(1)
			go func(c Case) {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				res := r.runCase(ctx, c)
				results.add(res)
			}(c)
		}
	}
	wg.Wait()
	return results
}

func (r *Runner) runCase(ctx context.Context, c Case) (res Result) {
	res.Case = c
	start := time.Now()
	defer func() {
		if rec := recover(); rec != nil {
			res.Status = StatusError
			res.Detail = fmt.Sprintf("panic: %v", rec)
		}
		res.Duration = time.Since(start)
	}()
	t := &T{Client: r.opts.Client, Feats: r.opts.Features}
	if err := c.Run(ctx, t); err != nil {
		res.Status = StatusError
		res.Detail = err.Error()
		return res
	}
	if len(t.failures) > 0 {
		res.Status = StatusFail
		res.Detail = fmt.Sprintf("%d assertion(s) failed: %v", len(t.failures), t.failures)
		return res
	}
	res.Status = StatusPass
	return res
}
