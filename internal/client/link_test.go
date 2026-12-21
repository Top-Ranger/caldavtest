package client

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strings"
	"sync"
	"testing"

	"caldavtest/internal/config"
)

func linkReferenceKey(link Link) string {
	return link.Context.String() + " | " + link.Target.String() + " | " + link.Relation
}

func linkReferenceKeys(links []Link) []string {
	keys := make([]string, 0, len(links))
	for _, link := range links {
		keys = append(keys, linkReferenceKey(link))
	}
	sort.Strings(keys)
	return keys
}

func TestParseLinkHeadersRFCReferences(t *testing.T) {
	contextURL, _ := url.Parse("https://example.test/dav/cal/alice/")
	values := []string{
		`</TheBook/chapter2>; rel="previous"; title*=UTF-8'de'letztes%20Kapitel, </TheBook/chapter4>; rel="next"; title*=UTF-8'de'n%c3%a4chstes%20Kapitel`,
		`<../other>; rel="start https://example.net/relation/other"; anchor="#foo"; x=y; x="second", <https://example.org/>; rel="copyright"; media="screen, print"; title="A \"quoted\" title"`,
		`<>; rel="self", </terms>; rel="copyright"; anchor="../context", <child>; rel="https://example.test/relation,a"`,
	}
	links, err := ParseLinkHeaders(values, contextURL)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"https://example.test/dav/cal/alice/ | https://example.test/TheBook/chapter2 | previous",
		"https://example.test/dav/cal/alice/ | https://example.test/TheBook/chapter4 | next",
		"https://example.test/dav/cal/alice/#foo | https://example.test/dav/cal/other | start",
		"https://example.test/dav/cal/alice/#foo | https://example.test/dav/cal/other | https://example.net/relation/other",
		"https://example.test/dav/cal/alice/ | https://example.org/ | copyright",
		"https://example.test/dav/cal/alice/ | https://example.test/dav/cal/alice/ | self",
		"https://example.test/dav/cal/context | https://example.test/terms | copyright",
		"https://example.test/dav/cal/alice/ | https://example.test/dav/cal/alice/child | https://example.test/relation,a",
	}
	sort.Strings(want)
	got := linkReferenceKeys(links)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("links:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	for _, link := range links {
		switch link.Relation {
		case "start", "https://example.net/relation/other":
			if got := link.Parameters["x"]; len(got) != 2 || got[0] != "y" || got[1] != "second" {
				t.Errorf("repeated x parameters = %q", got)
			}
		case "copyright":
			if link.Target.Host == "example.org" {
				if got := link.Parameters["media"]; len(got) != 1 || got[0] != "screen, print" {
					t.Errorf("media = %q", got)
				}
				if got := link.Parameters["title"]; len(got) != 1 || got[0] != `A "quoted" title` {
					t.Errorf("title = %q", got)
				}
			}
		case "previous":
			if got := link.Parameters["title*"]; len(got) != 1 || got[0] != "UTF-8'de'letztes%20Kapitel" {
				t.Errorf("title* = %q", got)
			}
		}
	}
}

func TestParseLinkHeadersFormsAndComparison(t *testing.T) {
	contextURL, _ := url.Parse("https://example.test/dav/cal/")
	for _, probe := range []struct {
		name   string
		values []string
	}{
		{name: "token", values: []string{`<child>; rel=alternate; x=y; flag`}},
		{name: "quoted and whitespace", values: []string{`  <child> ; REL = "alternate" ; X = "y" ; FLAG  `}},
		{name: "empty list elements", values: []string{`, <child>; rel=alternate; x=y; flag, ,`}},
	} {
		t.Run(probe.name, func(t *testing.T) {
			links, err := ParseLinkHeaders(probe.values, contextURL)
			if err != nil {
				t.Fatal(err)
			}
			if len(links) != 1 || links[0].Target.String() != "https://example.test/dav/cal/child" || !links[0].RelationEqual("ALTERNATE") {
				t.Fatalf("links = %+v", links)
			}
			if got := links[0].Parameters["x"]; len(got) != 1 || got[0] != "y" {
				t.Errorf("x = %q", got)
			}
			if got := links[0].Parameters["flag"]; len(got) != 1 || got[0] != "" {
				t.Errorf("flag = %q", got)
			}
		})
	}
	links, err := ParseLinkHeaders([]string{`<first>; rel="alternate"; rel="copyright"; title="one"; title="two"`}, contextURL)
	if err != nil {
		t.Fatal(err)
	}
	if len(links) != 1 || links[0].Relation != "alternate" || len(links[0].Parameters["rel"]) != 2 || len(links[0].Parameters["title"]) != 2 {
		t.Fatalf("duplicate parameters = %+v", links)
	}
	extension := Link{Relation: "HTTPS://EXAMPLE.TEST/Relation"}
	if !extension.RelationEqual("https://example.test/relation") {
		t.Error("extension relation comparison is case-sensitive")
	}
}

func TestParseLinkHeadersRejectsMalformedInput(t *testing.T) {
	contextURL, _ := url.Parse("https://example.test/dav/cal/")
	for _, probe := range []struct {
		name  string
		value string
	}{
		{name: "missing rel", value: `<x>`},
		{name: "empty rel", value: `<x>; rel=""`},
		{name: "leading relation space", value: `<x>; rel=" alternate"`},
		{name: "relative extension", value: `<x>; rel="example/rel"`},
		{name: "unclosed target", value: `<x; rel=self`},
		{name: "nested target", value: `<<x>>; rel=self`},
		{name: "unexpected close", value: `x>; rel=self`},
		{name: "unclosed quote", value: `<x>; rel="self`},
		{name: "trailing escape", value: `<x>; rel="self\`},
		{name: "bad parameter name", value: `<x>; rel=self; bad@=x`},
		{name: "missing parameter name", value: `<x>; rel=self; =x`},
		{name: "missing parameter value", value: `<x>; rel=self; x=`},
		{name: "invalid token value", value: `<x>; rel=self; x=two words`},
		{name: "trailing junk", value: `<x>; rel=self junk`},
		{name: "bad target escape", value: `<%zz>; rel=self`},
		{name: "raw target space", value: `<a b>; rel=self`},
		{name: "raw target quote", value: `<a"b>; rel=self`},
		{name: "raw target unicode", value: `<ä>; rel=self`},
		{name: "bad anchor", value: `<x>; rel=self; anchor="%zz"`},
	} {
		t.Run(probe.name, func(t *testing.T) {
			if links, err := ParseLinkHeaders([]string{probe.value}, contextURL); err == nil {
				t.Fatalf("malformed header passed with links %+v", links)
			}
		})
	}
	if _, err := ParseLinkHeaders([]string{`<x>; rel=self`}, nil); err == nil {
		t.Error("nil context passed")
	}
	relative, _ := url.Parse("/relative")
	if _, err := ParseLinkHeaders([]string{`<x>; rel=self`}, relative); err == nil {
		t.Error("relative context passed")
	}
}

func TestLogConcurrentWithRequests(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(204)
	}))
	defer srv.Close()
	cl, err := New(config.ClientConfig{Server: srv.URL, User: "u", Password: "p"})
	if err != nil {
		t.Fatal(err)
	}
	const workers = 4
	const iterations = 25
	errors := make(chan error, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < iterations; j++ {
				if _, err := cl.Do(context.Background(), Request{Method: "GET", Path: "/"}); err != nil {
					errors <- err
					return
				}
				_ = cl.Log()
			}
		}()
	}
	wg.Wait()
	close(errors)
	for err := range errors {
		t.Error(err)
	}
	if got := len(cl.Log()); got != workers*iterations {
		t.Fatalf("log length = %d, want %d", got, workers*iterations)
	}
}

func TestResponseURLUsesFinalRedirectTarget(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/dav/start":
			w.Header().Set("Location", "/dav/cal/?signature=secret")
			w.WriteHeader(307)
		case "/dav/cal/":
			w.WriteHeader(204)
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	cl, err := New(config.ClientConfig{Server: strings.Replace(srv.URL, "http://", "http://user:pass@", 1) + "/dav", User: "u", Password: "p"})
	if err != nil {
		t.Fatal(err)
	}
	resp, err := cl.Do(context.Background(), Request{Method: "OPTIONS", Path: "/start"})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Status != 204 || resp.URL == nil || resp.URL.String() != srv.URL+"/dav/cal/?signature=secret" {
		t.Fatalf("response status/URL = %d %v", resp.Status, resp.URL)
	}
	if resp.URL.User != nil {
		t.Fatal("response URL retained userinfo")
	}
	encoded, err := json.Marshal(resp)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "URL") || strings.Contains(string(encoded), "signature") || strings.Contains(string(encoded), "user:pass") {
		t.Fatalf("serialized response exposed URL data: %s", encoded)
	}
}
