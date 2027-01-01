package harness

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestRunCleanupDetachesParentCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	errs := RunCleanup(ctx, "detached test", time.Second, func(cleanupCtx context.Context) []error {
		if err := cleanupCtx.Err(); err != nil {
			return []error{err}
		}
		return nil
	})
	if len(errs) != 0 {
		t.Fatalf("cleanup errors = %v, want none", errs)
	}
}

func TestRunCleanupReturnsWarningWhenStuck(t *testing.T) {
	release := make(chan struct{})
	finished := make(chan struct{})
	started := time.Now()
	errs := RunCleanup(context.Background(), "stuck test", 20*time.Millisecond, func(context.Context) []error {
		defer close(finished)
		<-release
		return nil
	})
	if time.Since(started) > time.Second {
		t.Fatal("stuck cleanup did not return promptly")
	}
	if len(errs) != 1 || !strings.Contains(errs[0].Error(), "WARNING:") || !strings.Contains(errs[0].Error(), "fixtures may be left behind") {
		t.Fatalf("cleanup errors = %v, want loud leftover warning", errs)
	}
	close(release)
	<-finished
}

func TestRunCaseTimeoutReturnsError(t *testing.T) {
	release := make(chan struct{})
	finished := make(chan struct{})
	runner := New(Options{Features: testFeatures(), CaseTimeout: 20 * time.Millisecond})
	done := make(chan Result, 1)
	go func() {
		done <- runner.runCase(context.Background(), Case{ID: "stuck", Run: func(context.Context, *T) error {
			defer close(finished)
			<-release
			return nil
		}})
	}()
	select {
	case result := <-done:
		if result.Status != StatusError || !strings.Contains(result.Detail, "case exceeded per-case timeout") || !strings.Contains(result.Detail, "fixtures may be left behind") {
			t.Fatalf("result = %+v, want explicit timeout error", result)
		}
	case <-time.After(time.Second):
		t.Fatal("case watchdog did not return")
	}
	close(release)
	<-finished
}

func TestRunCaseDeadlineDoesNotRaceIntoPass(t *testing.T) {
	for index := 0; index < 20; index++ {
		runner := New(Options{Features: testFeatures(), CaseTimeout: time.Millisecond})
		result := runner.runCase(context.Background(), Case{ID: "deadline", Run: func(ctx context.Context, _ *T) error {
			<-ctx.Done()
			return nil
		}})
		if result.Status != StatusError || !strings.Contains(result.Detail, "case exceeded per-case timeout") {
			t.Fatalf("iteration %d result = %+v, want timeout error", index, result)
		}
	}
}

func TestRunCancellationReleasesQueuedCases(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	release := make(chan struct{})
	finished := make(chan struct{})
	started := make(chan struct{})
	runner := New(Options{Features: testFeatures(), Parallel: 1, Results: &Results{}})
	runner.Register(Group{Name: "g", Cases: []Case{
		{ID: "running", Group: "g", Run: func(context.Context, *T) error {
			defer close(finished)
			close(started)
			<-release
			return nil
		}},
		{ID: "queued", Group: "g", Run: func(ctx context.Context, _ *T) error {
			<-ctx.Done()
			return ctx.Err()
		}},
	}})
	done := make(chan *Results, 1)
	go func() {
		done <- runner.Run(ctx)
	}()
	time.Sleep(20 * time.Millisecond)
	cancel()
	select {
	case results := <-done:
		items := results.Snapshot()
		if len(items) != 2 {
			t.Fatalf("results = %d, want 2", len(items))
		}
		for _, result := range items {
			if result.Status != StatusError {
				t.Errorf("case %s status = %s, want ERROR", result.Case.ID, result.Status)
			}
		}
	case <-time.After(time.Second):
		t.Fatal("runner remained stuck after cancellation")
	}
	close(release)
	select {
	case <-started:
		<-finished
	default:
	}
}
