package client

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"caldavtest/internal/config"
)

func TestNoAuthSendsNoAuthorizationHeader(t *testing.T) {
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		if gotAuth == "" {
			w.Header().Set("WWW-Authenticate", `Basic realm="dav"`)
			w.WriteHeader(401)
			return
		}
		w.WriteHeader(200)
	}))
	defer srv.Close()
	cl, err := New(config.ClientConfig{Server: srv.URL, User: "u", Password: "p"})
	if err != nil {
		t.Fatal(err)
	}
	resp, err := cl.Do(context.Background(), Request{Method: "GET", Path: "/", NoAuth: true})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Status != 401 {
		t.Errorf("status = %d, want 401", resp.Status)
	}
	if gotAuth != "" {
		t.Errorf("Authorization header sent despite NoAuth: %q", gotAuth)
	}
	resp2, err := cl.Do(context.Background(), Request{Method: "GET", Path: "/"})
	if err != nil {
		t.Fatal(err)
	}
	if resp2.Status != 200 || gotAuth == "" {
		t.Errorf("authenticated request: status=%d auth=%q", resp2.Status, gotAuth)
	}
}

func TestRelativePathGetsLeadingSlash(t *testing.T) {
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.WriteHeader(200)
	}))
	defer srv.Close()
	cl, err := New(config.ClientConfig{Server: srv.URL, User: "u", Password: "p"})
	if err != nil {
		t.Fatal(err)
	}
	resp, err := cl.Do(context.Background(), Request{Method: "GET", Path: "dav/alice/cal/f.ics"})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Status != 200 {
		t.Fatalf("status = %d", resp.Status)
	}
	if gotPath != "/dav/alice/cal/f.ics" {
		t.Errorf("server saw path %q, want /dav/alice/cal/f.ics", gotPath)
	}
}

func TestNormalizePath(t *testing.T) {
	cases := map[string]string{
		"dav/alice/f.ics":         "/dav/alice/f.ics",
		"/dav/alice/f.ics":        "/dav/alice/f.ics",
		"*":                       "*",
		"https://other.example/x": "https://other.example/x",
		"http://other.example/y":  "http://other.example/y",
		"":                        "/",
	}
	for in, want := range cases {
		if got := normalizePath(in); got != want {
			t.Errorf("normalizePath(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestEscapedHrefIsNotDoubleEncoded(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.RequestURI
		w.WriteHeader(204)
	}))
	defer srv.Close()
	c, err := New(config.ClientConfig{Server: srv.URL, User: "alice@example.com", Password: "x"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Do(context.Background(), Request{Method: "GET", Path: "/dav/cal/alice%40example.com/a%20b/"}); err != nil {
		t.Fatal(err)
	}
	if got != "/dav/cal/alice%40example.com/a%20b/" {
		t.Errorf("request URI = %q", got)
	}
	if uri := c.requestURI("/dav/cal/alice%40example.com/"); uri != "/dav/cal/alice%40example.com/" {
		t.Errorf("requestURI = %q", uri)
	}
}

func TestAbsoluteURLPreservesQuery(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.RequestURI
		w.WriteHeader(204)
	}))
	defer srv.Close()
	c, err := New(config.ClientConfig{Server: srv.URL, User: "alice", Password: "x"})
	if err != nil {
		t.Fatal(err)
	}
	rawurl := srv.URL + "/dav/dst.txt?caldavtest=destination"
	if _, err := c.Do(context.Background(), Request{Method: "GET", Path: rawurl}); err != nil {
		t.Fatal(err)
	}
	want := "/dav/dst.txt?caldavtest=destination"
	if got != want {
		t.Errorf("request URI = %q, want %q", got, want)
	}
	if uri := c.requestURI(rawurl); uri != want {
		t.Errorf("requestURI = %q, want %q", uri, want)
	}
}

func TestThrottledRequestIsRetriedAfterRetryAfter(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(429)
			return
		}
		w.WriteHeader(204)
	}))
	defer srv.Close()
	c, err := New(config.ClientConfig{Server: srv.URL, User: "alice", Password: "x"})
	if err != nil {
		t.Fatal(err)
	}
	resp, err := c.Do(context.Background(), Request{Method: "GET", Path: "/"})
	if err != nil || resp.Status != 204 || calls != 2 {
		t.Fatalf("status/err/calls = %v/%v/%d", resp, err, calls)
	}
	calls = 0
	resp, err = c.Do(context.Background(), Request{Method: "GET", Path: "/", NoThrottleRetry: true})
	if err != nil || resp.Status != 429 || calls != 1 {
		t.Fatalf("NoThrottleRetry: status/err/calls = %v/%v/%d", resp, err, calls)
	}
}

func TestRetryAfterParsing(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	if d, ok := retryAfter("19", now); !ok || d < 19*time.Second || d > 20*time.Second {
		t.Errorf("seconds form: %v %v", d, ok)
	}
	if d, ok := retryAfter(now.Add(30*time.Second).Format(http.TimeFormat), now); !ok || d < 30*time.Second || d > 31*time.Second {
		t.Errorf("date form: %v %v", d, ok)
	}
	for _, bad := range []string{"", "soon", "-5"} {
		if _, ok := retryAfter(bad, now); ok {
			t.Errorf("%q should not parse", bad)
		}
	}
}
