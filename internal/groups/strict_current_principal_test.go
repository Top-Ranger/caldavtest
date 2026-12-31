package groups

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"caldavtest/internal/harness"
)

func TestStrictCurrentPrincipalReferenceProfiles(t *testing.T) {
	want := []strictCurrentPrincipalProfile{
		{name: "patch-file-set", patch: "set"},
		{name: "patch-file-remove", patch: "remove"},
		{name: "patch-collection-set", collection: true, patch: "set"},
		{name: "patch-collection-remove", collection: true, patch: "remove"},
		{name: "copy-file", method: "COPY"},
		{name: "copy-collection", method: "COPY", collection: true},
		{name: "move-file", method: "MOVE"},
		{name: "move-collection", method: "MOVE", collection: true},
	}
	if got := strictCurrentPrincipalProfiles(); !reflect.DeepEqual(got, want) {
		t.Errorf("profiles = %+v, want %+v", got, want)
	}
}

func TestStrictCurrentPrincipalAliasReferences(t *testing.T) {
	baseline := strictCurrentPrincipalBaseline{
		href:    "http://example.test/principals/alice/",
		aliases: []string{"http://example.test/principals/alice/", "http://example.test/principals/alice-alias/"},
	}
	for _, test := range []struct {
		href string
		want bool
	}{
		{href: "http://example.test/principals/alice/", want: true},
		{href: "http://example.test/principals/alice", want: true},
		{href: "http://example.test/principals/alice-alias/", want: true},
		{href: "/principals/alice/", want: true},
		{href: "http://example.test/principals/bob/", want: false},
		{href: "https://example.test/principals/alice/", want: false},
	} {
		if got := strictCurrentPrincipalAliasContains(baseline.aliases, test.href); got != test.want {
			t.Errorf("alias contains %q = %v, want %v", test.href, got, test.want)
		}
	}
	other := strictCurrentPrincipalBaseline{aliases: []string{"http://example.test/principals/bob/"}}
	if strictCurrentPrincipalAliasesOverlap(baseline, other) {
		t.Error("distinct principal aliases overlap")
	}
	other.aliases = append(other.aliases, "http://example.test/principals/alice-alias/")
	if !strictCurrentPrincipalAliasesOverlap(baseline, other) {
		t.Error("shared alternate principal alias was not detected")
	}
}

func TestStrictCurrentPrincipalRegistration(t *testing.T) {
	runner := harness.New(harness.Options{})
	registerStrictCurrentPrincipal(runner)
	groups := runner.Groups()
	if len(groups) != 1 || groups[0].Name != "strict-current-principal" || len(groups[0].Cases) != 1 {
		t.Fatalf("registered groups = %+v", groups)
	}
	testCase := groups[0].Cases[0]
	if testCase.ID != strictCurrentPrincipalCaseID || testCase.Group != "strict-current-principal" || testCase.Kind != harness.Negative {
		t.Errorf("registered case = %+v", testCase)
	}
}

func strictCurrentPrincipalCheckResidual(t *testing.T, fake *strictCurrentPrincipalFake, clean bool) {
	t.Helper()
	fake.mu.Lock()
	defer fake.mu.Unlock()
	existing, ok := fake.nodes["/dav/existing.txt"]
	if !ok || string(existing.body) != "preexisting-sentinel" {
		t.Errorf("preexisting sentinel changed: %+v", existing)
	}
	if clean {
		if len(fake.nodes) != 3 || !fake.nodes["/"].collection || fake.nodes["/dav"].collection == false {
			t.Errorf("residual nodes = %+v, want only the three initial nodes", fake.nodes)
		}
		return
	}
	if len(fake.nodes) <= 3 {
		t.Errorf("cleanup fault left no generated residual nodes: %+v", fake.nodes)
	}
}

func TestStrictCurrentPrincipalWire(t *testing.T) {
	fake, items := runStrictCurrentPrincipalFakeCase(t, nil)
	if len(items) != 1 || items[0].Status != harness.StatusPass {
		t.Fatalf("wire result = %+v", items)
	}
	strictCurrentPrincipalCheckCounters(t, fake, "compliant")
	strictCurrentPrincipalCheckResidual(t, fake, true)
	fake.mu.Lock()
	defer fake.mu.Unlock()
	sets := 0
	removes := 0
	copies := 0
	moves := 0
	unauthenticated := 0
	deletes := map[string]int{}
	for _, request := range fake.requests {
		switch request.method {
		case "PROPPATCH":
			if !strings.Contains(request.body, "current-user-principal") {
				t.Errorf("PROPPATCH body omitted current-user-principal: %q", request.body)
			}
			switch {
			case strings.Contains(request.body, "<set>"):
				sets++
				if !strings.Contains(request.body, "/principals/bob") {
					t.Errorf("set probe did not forge Bob's principal: %q", request.body)
				}
			case strings.Contains(request.body, "<remove>"):
				removes++
			}
		case "COPY", "MOVE":
			if request.method == "COPY" {
				copies++
			} else {
				moves++
			}
			destination, err := url.Parse(request.destination)
			if err != nil || destination.Scheme != "http" || destination.Host != request.host {
				t.Errorf("Destination = %q, host = %q, want same-origin HTTP", request.destination, request.host)
			}
			if request.overwrite != "F" {
				t.Errorf("Overwrite = %q, want F", request.overwrite)
			}
			wantDepth := "0"
			if request.method == "MOVE" || strings.Contains(request.path, "collection") {
				wantDepth = "infinity"
			}
			if request.depth != wantDepth {
				t.Errorf("%s Depth = %q, want %q", request.path, request.depth, wantDepth)
			}
		case "PROPFIND":
			if request.user == "" && strings.Contains(request.body, "current-user-principal") {
				unauthenticated++
			}
		case "DELETE":
			deletes[request.path]++
			if request.path == "/dav/existing.txt" {
				t.Errorf("preexisting sentinel was deleted")
			}
		}
	}
	if sets != 2 || removes != 2 || copies != 2 || moves != 2 || unauthenticated != 4 {
		t.Errorf("wire set/remove/COPY/MOVE/unauthenticated = %d/%d/%d/%d/%d, want 2/2/2/2/4", sets, removes, copies, moves, unauthenticated)
	}
	for path, count := range deletes {
		if count != 2 {
			t.Errorf("DELETE %s count = %d, want two cleanup passes", path, count)
		}
	}
}

func TestStrictCurrentPrincipalCrossOriginPrincipalNotDereferenced(t *testing.T) {
	var externalRequests atomic.Int32
	external := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		externalRequests.Add(1)
		w.WriteHeader(500)
	}))
	defer external.Close()
	fake, items := runStrictCurrentPrincipalFakeCase(t, func(fake *strictCurrentPrincipalFake) {
		fake.fault = "cross-origin-principal"
		fake.crossOrigin = external.URL
	})
	if len(items) != 1 || items[0].Status != harness.StatusSkip || !strings.Contains(items[0].Detail, "not dereferenced") {
		t.Fatalf("cross-origin principal result = %+v", items)
	}
	if got := externalRequests.Load(); got != 0 {
		t.Errorf("cross-origin principal was dereferenced %d times", got)
	}
	strictCurrentPrincipalCheckCounters(t, fake, "cross-origin principal")
}
