package fixtures

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
)

func newTestRun(t *testing.T) *Run {
	t.Helper()
	cl, err := client.New(config.ClientConfig{Server: "http://127.0.0.1:1", User: "u", Password: "p"})
	if err != nil {
		t.Fatal(err)
	}
	return NewRun(cl, 42, []string{"home/caldavtest-"})
}

func TestRunNamespaceAndPath(t *testing.T) {
	r := newTestRun(t)
	if r.Namespace == "" || r.ID == "" {
		t.Fatal("empty run ID/namespace")
	}
	if !strings.HasPrefix(r.Path("x"), r.Namespace+"-") {
		t.Errorf("Path = %q", r.Path("x"))
	}
}

func TestCheckAllowed(t *testing.T) {
	r := newTestRun(t)
	if err := r.checkAllowed("home/" + r.Namespace + "/cal"); err != nil {
		t.Errorf("own namespace rejected: %v", err)
	}
	if err := r.checkAllowed("home/other-user/cal"); err == nil {
		t.Error("foreign path accepted")
	}
	if err := r.checkAllowed("/etc/passwd"); err == nil {
		t.Error("absolute foreign path accepted")
	}
}

func TestRunNamespaceFormat(t *testing.T) {
	cl, _ := client.New(config.ClientConfig{Server: "http://127.0.0.1:1", User: "u", Password: "p"})
	r := NewRun(cl, 1234, nil)
	if !strings.HasPrefix(r.Namespace, "caldavtest-run-") {
		t.Errorf("namespace %q missing prefix", r.Namespace)
	}
	if !strings.HasPrefix(r.ID, "run-") {
		t.Errorf("run ID %q missing prefix", r.ID)
	}
}

func TestDoNormalizesDoubleSlash(t *testing.T) {
	if got := normalizePath("/" + "/home/ns/cal"); got != "/home/ns/cal" {
		t.Errorf("normalizePath double-slash = %q", got)
	}
}

func TestUntrackRemovesOnlyMatchingPaths(t *testing.T) {
	r := newTestRun(t)
	r.Track("/one")
	r.Track("/two")
	r.Track("/one")
	r.Untrack("one")
	if got := strings.Join(r.Created(), ","); got != "two" {
		t.Fatalf("created paths = %q, want two", got)
	}
}

func TestMKCOLRefusalIsUnsupported(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer server.Close()
	cl, err := client.New(config.ClientConfig{Server: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	run := NewRun(cl, 42, []string{"/"})
	if err := run.MKCOL(context.Background(), "collection"); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("MKCOL error = %v, want ErrUnsupported", err)
	}
}

func TestTrackLockRetainsTokenFromMultistatus(t *testing.T) {
	r := &Run{}
	r.trackLock(client.Request{Method: "LOCK", Path: "/locked"}, &client.Response{
		Status:  207,
		Headers: http.Header{"Lock-Token": []string{"<urn:uuid:test>"}},
	})
	tokens := r.locks["/locked"]
	if len(tokens) != 1 || tokens[0] != "urn:uuid:test" {
		t.Fatalf("tracked tokens = %q, want urn:uuid:test", tokens)
	}
}

func TestCleanupVerificationStatuses(t *testing.T) {
	for _, test := range []struct {
		name           string
		getStatus      int
		propfindStatus int
		wantPropfind   bool
		wantError      bool
	}{
		{name: "GET 404", getStatus: 404, propfindStatus: 500},
		{name: "GET 405 with PROPFIND 404", getStatus: 405, propfindStatus: 404, wantPropfind: true},
		{name: "GET 500 with PROPFIND 404", getStatus: 500, propfindStatus: 404, wantPropfind: true},
		{name: "both still present", getStatus: 500, propfindStatus: 500, wantPropfind: true, wantError: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			propfinds := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.Method {
				case "DELETE":
					w.WriteHeader(204)
				case "GET":
					w.WriteHeader(test.getStatus)
				case "PROPFIND":
					propfinds++
					w.WriteHeader(test.propfindStatus)
				default:
					w.WriteHeader(405)
				}
			}))
			defer server.Close()
			cl, err := client.New(config.ClientConfig{Server: server.URL})
			if err != nil {
				t.Fatal(err)
			}
			run := NewRun(cl, 42, []string{"/"})
			run.Track("cleanup")
			errs := run.Cleanup(context.Background())
			if test.wantError && len(errs) != 1 {
				t.Fatalf("cleanup errors = %v, want one", errs)
			}
			if !test.wantError && len(errs) != 0 {
				t.Fatalf("cleanup errors = %v, want none", errs)
			}
			if test.wantPropfind && propfinds != 1 || !test.wantPropfind && propfinds != 0 {
				t.Fatalf("PROPFIND count = %d, wantPropfind %t", propfinds, test.wantPropfind)
			}
		})
	}
}

type cleanupRoundTripFunc func(*http.Request) (*http.Response, error)

func (f cleanupRoundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func cleanupTransportResponse(r *http.Request, status int) *http.Response {
	return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("")), Request: r}
}

func TestCleanupVerificationTransportErrors(t *testing.T) {
	for _, test := range []struct {
		name           string
		propfindStatus int
		propfindError  bool
		wantError      bool
	}{
		{name: "PROPFIND 404 proves deletion", propfindStatus: 404},
		{name: "both transports fail", propfindError: true, wantError: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			transport := &http.Transport{}
			transport.RegisterProtocol("mock", cleanupRoundTripFunc(func(r *http.Request) (*http.Response, error) {
				switch r.Method {
				case "DELETE":
					return cleanupTransportResponse(r, 204), nil
				case "GET":
					return nil, errors.New("GET transport failure")
				case "PROPFIND":
					if test.propfindError {
						return nil, errors.New("PROPFIND transport failure")
					}
					return cleanupTransportResponse(r, test.propfindStatus), nil
				default:
					return cleanupTransportResponse(r, 405), nil
				}
			}))
			defer transport.CloseIdleConnections()
			cl, err := client.NewWithTransport(config.ClientConfig{Server: "mock://127.0.0.1"}, transport)
			if err != nil {
				t.Fatal(err)
			}
			run := NewRun(cl, 42, []string{"/"})
			run.Track("cleanup")
			errs := run.Cleanup(context.Background())
			if test.wantError {
				if len(errs) != 1 || !strings.Contains(errs[0].Error(), "GET transport failure") || !strings.Contains(errs[0].Error(), "PROPFIND transport failure") {
					t.Fatalf("cleanup errors = %v, want both transport failures", errs)
				}
			} else if len(errs) != 0 {
				t.Fatalf("cleanup errors = %v, want none", errs)
			}
		})
	}
}
