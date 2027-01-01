package client

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"

	"caldavtest/internal/config"
)

func TestSameOriginRedirectChainPreservesPropfind(t *testing.T) {
	var mu sync.Mutex
	var requests []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		requests = append(requests, r.Method+" "+r.URL.EscapedPath()+" "+string(body))
		mu.Unlock()
		if r.Header.Get("Authorization") == "" {
			t.Errorf("same-origin redirect omitted Authorization")
		}
		switch r.URL.EscapedPath() {
		case "/dav/start":
			w.Header().Set("Location", "next")
			w.Header().Set("Cache-Control", "no-cache")
			w.WriteHeader(http.StatusTemporaryRedirect)
		case "/dav/next":
			w.Header().Set("Location", "../final")
			w.Header().Add("Cache-Control", "max-age=60")
			w.Header().Add("Cache-Control", "private")
			w.WriteHeader(http.StatusPermanentRedirect)
		case "/final":
			if r.Method != "PROPFIND" || r.Header.Get("Depth") != "0" || string(body) != "payload" {
				t.Errorf("final request = %s %s body %q", r.Method, r.Header.Get("Depth"), body)
			}
			w.WriteHeader(http.StatusMultiStatus)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	cl, err := New(config.ClientConfig{Server: server.URL, User: "alice", Password: "secret", Auth: "basic"})
	if err != nil {
		t.Fatal(err)
	}
	response, err := cl.Do(context.Background(), Request{
		Method: "PROPFIND", Path: "/dav/start", Body: []byte("payload"), Headers: map[string]string{"Depth": "0"}, SameOriginRedirect: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if response.Status != http.StatusMultiStatus || response.URL.String() != server.URL+"/final" {
		t.Fatalf("response = %d %v", response.Status, response.URL)
	}
	if len(response.Redirects) != 2 {
		t.Fatalf("redirects = %+v", response.Redirects)
	}
	first := response.Redirects[0]
	if first.Status != 307 || first.URL.String() != server.URL+"/dav/start" || first.Location != "next" || !reflect.DeepEqual(first.CacheControl, []string{"no-cache"}) {
		t.Errorf("first redirect = %+v", first)
	}
	second := response.Redirects[1]
	if second.Status != 308 || second.URL.String() != server.URL+"/dav/next" || second.Location != "../final" || !reflect.DeepEqual(second.CacheControl, []string{"max-age=60", "private"}) {
		t.Errorf("second redirect = %+v", second)
	}
	mu.Lock()
	defer mu.Unlock()
	want := []string{"PROPFIND /dav/start payload", "PROPFIND /dav/next payload", "PROPFIND /final payload"}
	if !reflect.DeepEqual(requests, want) {
		t.Errorf("requests = %v, want %v", requests, want)
	}
}

func TestSameOriginRedirectMethodSemantics(t *testing.T) {
	for _, profile := range []struct {
		status     int
		wantMethod string
		wantBody   string
	}{
		{status: 301, wantMethod: "PROPFIND", wantBody: "payload"},
		{status: 302, wantMethod: "PROPFIND", wantBody: "payload"},
		{status: 303, wantMethod: "GET"},
		{status: 307, wantMethod: "PROPFIND", wantBody: "payload"},
		{status: 308, wantMethod: "PROPFIND", wantBody: "payload"},
	} {
		t.Run(http.StatusText(profile.status), func(t *testing.T) {
			var method string
			var body string
			var contentType string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/start" {
					w.Header().Set("Location", "/final")
					w.WriteHeader(profile.status)
					return
				}
				content, _ := io.ReadAll(r.Body)
				method = r.Method
				body = string(content)
				contentType = r.Header.Get("Content-Type")
				w.WriteHeader(http.StatusNoContent)
			}))
			defer server.Close()
			cl, err := New(config.ClientConfig{Server: server.URL, User: "alice", Password: "secret", Auth: "basic"})
			if err != nil {
				t.Fatal(err)
			}
			response, err := cl.Do(context.Background(), Request{Method: "PROPFIND", Path: "/start", Body: []byte("payload"), SameOriginRedirect: true})
			if err != nil {
				t.Fatal(err)
			}
			if response.Status != http.StatusNoContent || method != profile.wantMethod || body != profile.wantBody || len(response.Redirects) != 1 {
				t.Errorf("response/method/body/redirects = %d/%s/%q/%d", response.Status, method, body, len(response.Redirects))
			}
			if profile.wantBody != "" && contentType != "application/xml; charset=utf-8" {
				t.Errorf("redirected Content-Type = %q, want application/xml; charset=utf-8", contentType)
			}
		})
	}
}

func TestSameOriginRedirectStopsBeforeCrossOriginTarget(t *testing.T) {
	var externalRequests atomic.Int32
	external := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		externalRequests.Add(1)
		w.WriteHeader(http.StatusMultiStatus)
	}))
	defer external.Close()
	var sourceRequests atomic.Int32
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sourceRequests.Add(1)
		switch r.URL.Path {
		case "/start":
			w.Header().Set("Location", "/hop")
			w.WriteHeader(http.StatusTemporaryRedirect)
		case "/hop":
			w.Header().Set("Location", external.URL+"/final")
			w.WriteHeader(http.StatusPermanentRedirect)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer source.Close()
	cl, err := New(config.ClientConfig{Server: source.URL, User: "alice", Password: "secret", Auth: "basic"})
	if err != nil {
		t.Fatal(err)
	}
	response, err := cl.Do(context.Background(), Request{Method: "PROPFIND", Path: "/start", Body: []byte("payload"), SameOriginRedirect: true})
	if err != nil {
		t.Fatal(err)
	}
	if response.Status != http.StatusPermanentRedirect || response.URL.String() != source.URL+"/hop" || len(response.Redirects) != 1 {
		t.Fatalf("response = %+v", response)
	}
	if response.Redirects[0].URL.String() != source.URL+"/start" || response.Headers.Get("Location") != external.URL+"/final" {
		t.Errorf("redirect evidence = %+v Location %q", response.Redirects, response.Headers.Get("Location"))
	}
	if sourceRequests.Load() != 2 || externalRequests.Load() != 0 {
		t.Errorf("source/external requests = %d/%d, want 2/0", sourceRequests.Load(), externalRequests.Load())
	}
}
