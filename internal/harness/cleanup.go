package harness

import (
	"context"
	"fmt"
	"os"
	"runtime"
	"time"
)

func warnCleanup(label string, timeout time.Duration, cause error) error {
	err := fmt.Errorf("WARNING: cleanup %s exceeded %s: %w; fixtures may be left behind; clean the dedicated test accounts before rerunning", label, timeout, cause)
	fmt.Fprintln(os.Stderr, err)
	return err
}

func CleanupContext(ctx context.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
	label := "deferred cleanup"
	if programCounter, _, _, ok := runtime.Caller(1); ok {
		if function := runtime.FuncForPC(programCounter); function != nil {
			label = function.Name()
		}
	}
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
	timer := time.AfterFunc(timeout, func() {
		warnCleanup(label, timeout, context.DeadlineExceeded)
	})
	return cleanupCtx, func() {
		timer.Stop()
		cancel()
	}
}

func RunCleanup(ctx context.Context, label string, timeout time.Duration, fn func(context.Context) []error) []error {
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
	defer cancel()
	done := make(chan []error, 1)
	go func() {
		var errs []error
		defer func() {
			if recovered := recover(); recovered != nil {
				errs = append(errs, fmt.Errorf("cleanup %s panic: %v", label, recovered))
			}
			done <- errs
		}()
		errs = fn(cleanupCtx)
	}()
	warn := func() error {
		return warnCleanup(label, timeout, cleanupCtx.Err())
	}
	select {
	case errs := <-done:
		if cleanupCtx.Err() != nil {
			errs = append(errs, warn())
		}
		return errs
	case <-cleanupCtx.Done():
		return []error{warn()}
	}
}
