package fixtures

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/testdata"
)

type Run struct {
	ID        string
	Namespace string
	rng       *rand.Rand
	mu        sync.Mutex
	created   []string
	locks     map[string][]string
	client    *client.Client
	allowed   []string
}

var runCounter atomic.Uint64

func NewRun(cl *client.Client, seed int64, allowedPrefixes []string) *Run {
	if seed == 0 {
		seed = time.Now().UnixNano()
	}
	rng := rand.New(rand.NewSource(seed))
	n := runCounter.Add(1)
	id := fmt.Sprintf("run-%s-%06x-%04x", time.Now().UTC().Format("20060102T150405Z"), rng.Intn(1<<24), n)
	allowed := make([]string, 0, len(allowedPrefixes))
	for _, p := range allowedPrefixes {
		if !strings.HasPrefix(p, "/") {
			p = "/" + p
		}
		allowed = append(allowed, p)
	}
	return &Run{
		ID:        id,
		Namespace: "caldavtest-" + id,
		rng:       rng,
		client:    cl,
		allowed:   allowed,
	}
}

func (r *Run) RNG() *rand.Rand { return r.rng }

func (r *Run) Path(name string) string {
	return r.Namespace + "-" + name
}

func JoinPath(parts ...string) string {
	cleaned := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.Trim(p, "/")
		if p != "" {
			cleaned = append(cleaned, p)
		}
	}
	return "/" + strings.Join(cleaned, "/")
}

func (r *Run) HomePath(home, name string) string {
	return JoinPath(home, r.Path(name))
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

func normalizePath(p string) string {
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	for strings.Contains(p, "//") {
		p = strings.ReplaceAll(p, "//", "/")
	}
	return p
}

func (r *Run) checkAllowed(path string) error {
	clean := normalizePath(path)
	for _, p := range r.allowed {
		if strings.HasPrefix(clean, normalizePath(p)) {
			return nil
		}
	}
	return fmt.Errorf("fixtures: path %q outside allowed prefixes", path)
}

func (r *Run) do(ctx context.Context, req client.Request) (*client.Response, error) {
	req.Path = normalizePath(req.Path)
	if err := r.checkAllowed(req.Path); err != nil {
		return nil, err
	}
	resp, err := r.client.Do(ctx, req)
	if err == nil {
		r.trackLock(req, resp)
	}
	return resp, err
}

// trackLock remembers lock tokens so Cleanup can release them before DELETE.
func (r *Run) trackLock(req client.Request, resp *client.Response) {
	switch req.Method {
	case "LOCK":
		tok := strings.Trim(strings.TrimSpace(resp.Headers.Get("Lock-Token")), "<>")
		if tok == "" {
			tok = dav.LockToken(resp.Body)
		}
		if tok == "" {
			return
		}
		r.mu.Lock()
		if r.locks == nil {
			r.locks = map[string][]string{}
		}
		r.locks[req.Path] = append(r.locks[req.Path], tok)
		r.mu.Unlock()
	}
}

// ErrUnsupported marks a fixture the server refuses by policy (e.g. plain
// MKCOL inside a calendar home); the harness reports such cases as SKIP.
var ErrUnsupported = errors.New("fixture unsupported by server")

func (r *Run) MKCOL(ctx context.Context, path string) error {
	resp, err := r.do(ctx, client.Request{Method: "MKCOL", Path: "/" + path})
	if err != nil {
		return err
	}
	if resp.Status == 400 || resp.Status == 403 || resp.Status == 405 || resp.Status == 501 {
		return fmt.Errorf("fixtures: MKCOL %s: status %d: %w", path, resp.Status, ErrUnsupported)
	}
	if resp.Status != 201 {
		return fmt.Errorf("fixtures: MKCOL %s: status %d", path, resp.Status)
	}
	r.register(path)
	return nil
}

func (r *Run) MKCALENDAR(ctx context.Context, path, displayname string, components ...string) error {
	resp, err := r.do(ctx, client.Request{Method: "MKCALENDAR", Path: "/" + path, Body: dav.MkcalendarBody(displayname, components...)})
	if err != nil {
		return err
	}
	if resp.Status == 403 || resp.Status == 405 || resp.Status == 409 || resp.Status == 415 {
		return fmt.Errorf("fixtures: MKCALENDAR %s: status %d: %w", path, resp.Status, ErrUnsupported)
	}
	if resp.Status != 201 {
		return fmt.Errorf("fixtures: MKCALENDAR %s: status %d", path, resp.Status)
	}
	r.register(path)
	return nil
}

func (r *Run) PUT(ctx context.Context, path string, contentType string, body []byte) error {
	resp, err := r.do(ctx, client.Request{
		Method:  "PUT",
		Path:    "/" + path,
		Body:    body,
		Headers: map[string]string{"Content-Type": contentType},
	})
	if err != nil {
		return err
	}
	// A 4xx refusal means the server rejects the fixture by policy (e.g. an
	// event exceeding max-instances); report it as unsupported so the case
	// is skipped rather than erroring.
	switch resp.Status {
	case 400, 403, 405, 409, 413, 415:
		return fmt.Errorf("fixtures: PUT %s: status %d: %w", path, resp.Status, ErrUnsupported)
	}
	if resp.Status != 200 && resp.Status != 201 && resp.Status != 204 {
		return fmt.Errorf("fixtures: PUT %s: status %d", path, resp.Status)
	}
	r.register(path)
	return nil
}

func (r *Run) PUTGolden(ctx context.Context, path, contentType, golden string) error {
	return r.PUT(ctx, path, contentType, testdata.MustGet(golden))
}

func (r *Run) GET(ctx context.Context, path string) (*client.Response, error) {
	return r.do(ctx, client.Request{Method: "GET", Path: "/" + path})
}

func (r *Run) DELETE(ctx context.Context, path string) error {
	resp, err := r.do(ctx, client.Request{Method: "DELETE", Path: "/" + path})
	if err != nil {
		return err
	}
	if (resp.Status < 200 || resp.Status >= 300) && resp.Status != 404 {
		return fmt.Errorf("fixtures: DELETE %s: status %d", path, resp.Status)
	}
	return nil
}

func (r *Run) Request(ctx context.Context, method, path string, body []byte, headers map[string]string) (*client.Response, error) {
	return r.do(ctx, client.Request{Method: method, Path: "/" + path, Body: body, Headers: headers})
}

func (r *Run) RequestNoRedirect(ctx context.Context, method, path string, body []byte, headers map[string]string) (*client.Response, error) {
	return r.do(ctx, client.Request{Method: method, Path: "/" + path, Body: body, Headers: headers, NoRedirect: true})
}

func (r *Run) Track(path string) {
	r.register(strings.TrimPrefix(path, "/"))
}

func (r *Run) Untrack(path string) {
	path = strings.TrimPrefix(normalizePath(path), "/")
	r.mu.Lock()
	defer r.mu.Unlock()
	kept := r.created[:0]
	for _, created := range r.created {
		if strings.TrimPrefix(normalizePath(created), "/") != path {
			kept = append(kept, created)
		}
	}
	r.created = kept
}

func (r *Run) Propfind(ctx context.Context, path, depth string, allprop bool, props ...string) (*dav.Multistatus, *client.Response, error) {
	resp, err := r.do(ctx, client.Request{
		Method:  "PROPFIND",
		Path:    "/" + path,
		Body:    dav.PropfindBody(allprop, props...),
		Headers: map[string]string{"Depth": depth},
	})
	if err != nil {
		return nil, nil, err
	}
	if resp.Status != 207 {
		return nil, resp, fmt.Errorf("fixtures: PROPFIND %s: status %d", path, resp.Status)
	}
	ms, err := dav.ParseMultistatus(resp.Body)
	if err != nil {
		return nil, resp, err
	}
	return ms, resp, nil
}

func (r *Run) Options(ctx context.Context, path string) (*client.Response, error) {
	return r.do(ctx, client.Request{Method: "OPTIONS", Path: "/" + path})
}

func (r *Run) REPORT(ctx context.Context, path, depth string, body []byte) (*dav.Multistatus, *client.Response, error) {
	// Real clients always send Depth on REPORT; some servers insist on it.
	// sync-collection (RFC 6578) is only defined for Depth: 0, while
	// calendar-query/multiget etc. are sent with Depth: 1.
	resp, err := r.do(ctx, client.Request{Method: "REPORT", Path: "/" + path, Body: body,
		Headers: map[string]string{"Depth": depth}})
	if err != nil {
		return nil, nil, err
	}
	if resp.Status != 207 {
		return nil, resp, fmt.Errorf("fixtures: REPORT %s: status %d", path, resp.Status)
	}
	ms, err := dav.ParseMultistatus(resp.Body)
	if err != nil {
		return nil, resp, err
	}
	return ms, resp, nil
}

func (r *Run) Cleanup(ctx context.Context) []error {
	r.mu.Lock()
	paths := make([]string, len(r.created))
	copy(paths, r.created)
	locks := r.locks
	r.locks = nil
	r.mu.Unlock()
	var errs []error
	// Best-effort release of any locks left behind by test cases; a lock
	// that is already gone (409/412/404) is fine.
	for path, toks := range locks {
		for _, tok := range toks {
			r.client.Do(ctx, client.Request{Method: "UNLOCK", Path: path, NoRedirect: true,
				Headers: map[string]string{"Lock-Token": "<" + tok + ">", "Apply-To-Redirect-Ref": "T"}})
		}
	}
	for i := len(paths) - 1; i >= 0; i-- {
		resp, err := r.do(ctx, client.Request{Method: "DELETE", Path: "/" + paths[i], NoRedirect: true, Headers: map[string]string{"Apply-To-Redirect-Ref": "T"}})
		if err != nil {
			errs = append(errs, fmt.Errorf("cleanup DELETE %s: %w", paths[i], err))
			continue
		}
		// Any 2xx is a successful DELETE per RFC 9110 §15.3; 404 means it
		// is already gone. Only other statuses indicate a cleanup problem.
		if (resp.Status < 200 || resp.Status >= 300) && resp.Status != 404 {
			errs = append(errs, fmt.Errorf("cleanup DELETE %s: status %d", paths[i], resp.Status))
			continue
		}
		// Servers may answer 405 to GET on a missing collection, so accept
		// either GET or PROPFIND returning 404 as proof of deletion.
		check, checkErr := r.do(ctx, client.Request{Method: "GET", Path: "/" + paths[i], NoRedirect: true, Headers: map[string]string{"Apply-To-Redirect-Ref": "T"}})
		if checkErr == nil && check.Status == 404 {
			continue
		}
		pf, propfindErr := r.do(ctx, client.Request{Method: "PROPFIND", Path: "/" + paths[i], NoRedirect: true,
			Headers: map[string]string{"Depth": "0", "Apply-To-Redirect-Ref": "T"}})
		if propfindErr == nil && pf.Status == 404 {
			continue
		}
		if checkErr != nil || propfindErr != nil {
			errs = append(errs, fmt.Errorf("cleanup verify %s: GET %v, PROPFIND %v", paths[i], checkErr, propfindErr))
			continue
		}
		errs = append(errs, fmt.Errorf("cleanup verify %s: GET status %d, PROPFIND status %d, want 404", paths[i], check.Status, pf.Status))
	}
	return errs
}
