package groups

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

const strictLinkValidHeaderA = `</cal/resource>; rel="alternate"; title="comma, quoted", <../other>; rel="start https://example.test/relation"; anchor="#context"`
const strictLinkValidHeaderB = `<https://example.test/absolute>; rel="copyright"; x=y, <>; rel="self"`

type strictLinkFake struct {
	mu         sync.Mutex
	options    []string
	propfind   []string
	preface    []string
	redirect   bool
	requests   []string
	unexpected []string
}

func (f *strictLinkFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.requests = append(f.requests, r.Method+" "+r.URL.Path)
	f.mu.Unlock()
	if f.redirect && r.Method == "OPTIONS" && r.URL.Path == "/dav/cal/" {
		w.Header().Set("Location", "/dav/final/")
		w.WriteHeader(307)
		return
	}
	if r.Method == "GET" && r.URL.Path == "/dav/preface" {
		for _, value := range f.preface {
			w.Header().Add("Link", value)
		}
		w.WriteHeader(200)
		return
	}
	switch r.Method {
	case "OPTIONS":
		for _, value := range f.options {
			w.Header().Add("Link", value)
		}
		w.WriteHeader(200)
	case "PROPFIND":
		for _, value := range f.propfind {
			w.Header().Add("Link", value)
		}
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(207)
		_, _ = w.Write([]byte(`<D:multistatus xmlns:D="DAV:"/>`))
	default:
		f.mu.Lock()
		f.unexpected = append(f.unexpected, r.Method+" "+r.URL.Path)
		f.mu.Unlock()
		w.WriteHeader(405)
	}
}

func (f *strictLinkFake) requestSnapshot() ([]string, []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string{}, f.requests...), append([]string{}, f.unexpected...)
}

func runStrictLinkFakeCase(t *testing.T, fake *strictLinkFake) []harness.Result {
	t.Helper()
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	cl, err := client.New(config.ClientConfig{Server: srv.URL + "/dav", User: "alice", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	if len(fake.preface) != 0 {
		resp, err := cl.Do(context.Background(), client.Request{Method: "GET", Path: "/preface"})
		if err != nil {
			t.Fatal(err)
		}
		if resp.Status != 200 {
			t.Fatalf("preface status = %d", resp.Status)
		}
	}
	features := &discovery.Features{CalendarHome: "/cal/", HasCalendar: true}
	results := &harness.Results{}
	runner := harness.New(harness.Options{
		Client: cl, Features: features, Results: results, Seed: 34,
		FixturePrefixes: []string{"/cal/"},
	})
	registerStrictLink(runner)
	runner.RunSelected(context.Background(), []string{"19f.9-link-header-semantics"})
	return results.Snapshot()
}

func TestStrictLinkHeaderEndToEnd(t *testing.T) {
	for _, profile := range []struct {
		name         string
		options      []string
		propfind     []string
		preface      []string
		redirect     bool
		want         harness.Status
		wantDetail   string
		wantRequests int
	}{
		{name: "repeated headers and quoted commas", options: []string{strictLinkValidHeaderA, strictLinkValidHeaderB}, want: harness.StatusPass, wantDetail: "parsed 5 links from 2 Link headers", wantRequests: 2},
		{name: "combined response headers independent of order", options: []string{strictLinkValidHeaderB, strictLinkValidHeaderA}, propfind: []string{strictLinkValidHeaderA, strictLinkValidHeaderB}, want: harness.StatusPass, wantDetail: "parsed 10 links from 4 Link headers", wantRequests: 2},
		{name: "token quoted and whitespace forms", options: []string{`  <child> ; REL = "alternate" ; X = "y" `, `<../other>; rel=start; anchor = "../context"`}, want: harness.StatusPass, wantDetail: "parsed 2 links from 2 Link headers", wantRequests: 2},
		{name: "no emitted headers", want: harness.StatusPass, wantDetail: "parsed 0 links from 0 Link headers", wantRequests: 2},
		{name: "prior discovery log", preface: []string{strictLinkValidHeaderA, strictLinkValidHeaderB}, want: harness.StatusPass, wantDetail: "parsed 5 links from 2 Link headers", wantRequests: 3},
		{name: "redirect final context", options: []string{strictLinkValidHeaderA, strictLinkValidHeaderB}, redirect: true, want: harness.StatusPass, wantDetail: "parsed 5 links from 2 Link headers", wantRequests: 3},
		{name: "missing rel", options: []string{`<x>; title="missing"`}, want: harness.StatusFail, wantDetail: "missing rel parameter", wantRequests: 2},
		{name: "unclosed quoted string", options: []string{`<x>; rel="self`}, want: harness.StatusFail, wantDetail: "unterminated quoted-string", wantRequests: 2},
		{name: "invalid target", options: []string{`<%zz>; rel=self`}, want: harness.StatusFail, wantDetail: "target", wantRequests: 2},
		{name: "malformed repeated header after valid", options: []string{strictLinkValidHeaderA, `<x>`}, want: harness.StatusFail, wantDetail: "missing rel parameter", wantRequests: 2},
		{name: "invalid anchor", options: []string{`<x>; rel=self; anchor="%zz"`}, want: harness.StatusFail, wantDetail: "anchor", wantRequests: 2},
		{name: "relative extension relation", options: []string{`<x>; rel="example/rel"`}, want: harness.StatusFail, wantDetail: "invalid relation type", wantRequests: 2},
		{name: "raw unicode target", options: []string{`<ä>; rel=self`}, want: harness.StatusFail, wantDetail: "invalid URI-reference byte", wantRequests: 2},
	} {
		t.Run(profile.name, func(t *testing.T) {
			fake := &strictLinkFake{options: profile.options, propfind: profile.propfind, preface: profile.preface, redirect: profile.redirect}
			items := runStrictLinkFakeCase(t, fake)
			if len(items) != 1 || items[0].Status != profile.want || !strings.Contains(items[0].Detail, profile.wantDetail) {
				t.Fatalf("Link result = %+v, want %s containing %q", items, profile.want, profile.wantDetail)
			}
			requests, unexpected := fake.requestSnapshot()
			if len(requests) != profile.wantRequests {
				t.Errorf("requests = %q, want %d", requests, profile.wantRequests)
			}
			if len(unexpected) != 0 {
				t.Errorf("unexpected requests = %q", unexpected)
			}
		})
	}
}
