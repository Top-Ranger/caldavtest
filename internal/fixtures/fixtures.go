package fixtures

import (
	"context"
	"fmt"
	"math/rand"
	"sync"
	"time"

	"caldavtest/internal/client"
)

type Run struct {
	ID        string
	Namespace string
	rng       *rand.Rand
	mu        sync.Mutex
	created   []string
	client    *client.Client
	allowed   []string
}

func NewRun(cl *client.Client, seed int64, allowedPrefixes []string) *Run {
	if seed == 0 {
		seed = time.Now().UnixNano()
	}
	rng := rand.New(rand.NewSource(seed))
	id := fmt.Sprintf("run-%s-%06x", time.Now().UTC().Format("20060102T150405Z"), rng.Intn(1<<24))
	return &Run{
		ID:        id,
		Namespace: "caldavtest-" + id,
		rng:       rng,
		client:    cl,
		allowed:   allowedPrefixes,
	}
}

func (r *Run) Seed() int64 { return r.rng.Int63() }

func (r *Run) Path(name string) string {
	return r.Namespace + "/" + name
}

func (r *Run) register(href string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.created = append(r.created, href)
}

func (r *Run) Created() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]string, len(r.created))
	copy(out, r.created)
	return out
}

func (r *Run) checkAllowed(path string) error {
	for _, p := range r.allowed {
		if len(path) >= len(p) && path[:len(p)] == p {
			return nil
		}
	}
	return fmt.Errorf("fixtures: path %q outside allowed prefixes", path)
}

func (r *Run) MKCOL(ctx context.Context, path string) error {
	if err := r.checkAllowed(path); err != nil {
		return err
	}
	resp, err := r.client.Do(ctx, client.Request{Method: "MKCOL", Path: "/" + path})
	if err != nil {
		return err
	}
	if resp.Status != 201 {
		return fmt.Errorf("fixtures: MKCOL %s: status %d", path, resp.Status)
	}
	r.register(path)
	return nil
}

func (r *Run) PUT(ctx context.Context, path string, contentType string, body []byte) error {
	if err := r.checkAllowed(path); err != nil {
		return err
	}
	resp, err := r.client.Do(ctx, client.Request{
		Method:  "PUT",
		Path:    "/" + path,
		Body:    body,
		Headers: map[string]string{"Content-Type": contentType},
	})
	if err != nil {
		return err
	}
	if resp.Status != 201 && resp.Status != 204 {
		return fmt.Errorf("fixtures: PUT %s: status %d", path, resp.Status)
	}
	r.register(path)
	return nil
}

func (r *Run) Cleanup(ctx context.Context) []error {
	r.mu.Lock()
	paths := make([]string, len(r.created))
	copy(paths, r.created)
	r.mu.Unlock()
	var errs []error
	for i := len(paths) - 1; i >= 0; i-- {
		resp, err := r.client.Do(ctx, client.Request{Method: "DELETE", Path: "/" + paths[i]})
		if err != nil {
			errs = append(errs, fmt.Errorf("cleanup DELETE %s: %w", paths[i], err))
			continue
		}
		if resp.Status != 204 && resp.Status != 404 {
			errs = append(errs, fmt.Errorf("cleanup DELETE %s: status %d", paths[i], resp.Status))
		}
	}
	return errs
}
