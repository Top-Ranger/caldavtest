package groups

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

func strictACLLifecycleFeatures() *discovery.Features {
	return &discovery.Features{
		DAVTokens: map[string]bool{"access-control": true, "2": true}, HasACL: true, HasSecondUser: true,
		CurrentPrincipal: "/principals/alice/", PlainHome: "/home/",
	}
}

func runStrictACLLifecycleCase(t *testing.T, fake *strictACLLifecycleFake, features *discovery.Features) harness.Result {
	t.Helper()
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	owner, err := client.New(config.ClientConfig{Server: server.URL, User: "alice", Auth: "basic"})
	if err != nil {
		t.Fatal(err)
	}
	var second *client.Client
	if features.HasSecondUser {
		second, err = client.New(config.ClientConfig{Server: server.URL, User: "bob", Auth: "basic"})
		if err != nil {
			t.Fatal(err)
		}
	}
	runner := harness.New(harness.Options{
		Client: owner, Client2: second, Features: features, Results: &harness.Results{}, Seed: 73,
		FixturePrefixes: []string{"/home/"}, Timeout: 60 * time.Second,
	})
	registerACL(runner)
	results := runner.RunSelected(context.Background(), []string{strictACLLifecycleCaseID}).Snapshot()
	if len(results) != 1 {
		t.Fatalf("got %d results, want one", len(results))
	}
	return results[0]
}

func runStrictACLLifecycleOptions(t *testing.T, options strictACLLifecycleFakeOptions) (harness.Result, *strictACLLifecycleFake) {
	t.Helper()
	fake := newStrictACLLifecycleFake(options)
	result := runStrictACLLifecycleCase(t, fake, strictACLLifecycleFeatures())
	strictACLLifecycleCheckCounters(t, fake)
	return result, fake
}

func strictACLLifecycleExpectResult(t *testing.T, result harness.Result, status harness.Status, detail string) {
	t.Helper()
	if result.Status != status || detail != "" && !strings.Contains(result.Detail, detail) {
		t.Fatalf("status = %s, detail = %s; want status %s containing %q", result.Status, result.Detail, status, detail)
	}
}

func TestStrictACLLifecycleCompliantDefault(t *testing.T) {
	t.Parallel()
	result, fake := runStrictACLLifecycleOptions(t, strictACLLifecycleFakeOptions{})
	strictACLLifecycleExpectResult(t, result, harness.StatusPass, "completed 7 applicable ACL MOVE/COPY/LOCK profiles")
	strictACLLifecycleCheckWire(t, fake)
	strictACLLifecycleFakeClean(t, fake)
}

func strictACLLifecycleCheckWire(t *testing.T, fake *strictACLLifecycleFake) {
	t.Helper()
	methods := map[string]bool{}
	names := map[string]bool{}
	moveCount := 0
	copyCount := 0
	bobLocked := 0
	bobControls := 0
	ownerLocked := 0
	firstDelete := -1
	lastUnlock := -1
	finalHome := -1
	for i, exchange := range fake.exchanges {
		methods[exchange.method] = true
		for name := range strictVersionLifecycleWireNames(exchange.body) {
			names[name] = true
		}
		if exchange.method == "MOVE" {
			moveCount++
			if got := exchange.header.Get("Depth"); got != "infinity" {
				t.Errorf("MOVE %s Depth = %q", exchange.path, got)
			}
			wantOverwrite := "F"
			if strings.Contains(exchange.path, "move-file-existing") {
				wantOverwrite = "T"
			}
			if got := exchange.header.Get("Overwrite"); got != wantOverwrite {
				t.Errorf("MOVE %s Overwrite = %q want %q", exchange.path, got, wantOverwrite)
			}
			strictACLLifecycleCheckDestination(t, exchange.header.Get("Destination"))
		}
		if exchange.method == "COPY" {
			copyCount++
			if got := exchange.header.Get("Depth"); got != "infinity" {
				t.Errorf("COPY %s Depth = %q", exchange.path, got)
			}
			if got := exchange.header.Get("Overwrite"); got != "F" {
				t.Errorf("COPY %s Overwrite = %q", exchange.path, got)
			}
			strictACLLifecycleCheckDestination(t, exchange.header.Get("Destination"))
		}
		if exchange.method == "LOCK" {
			if got := exchange.header.Get("Depth"); got != "0" {
				t.Errorf("LOCK %s Depth = %q", exchange.path, got)
			}
		}
		if exchange.method == "ACL" && exchange.user == "bob" {
			if token := exchange.header.Get("If"); token != "" {
				bobLocked++
				if !strings.Contains(token, "<") {
					t.Errorf("non-owner locked ACL %s If = %q", exchange.path, token)
				}
			} else {
				bobControls++
			}
		}
		if exchange.method == "ACL" && exchange.user == "alice" && strings.Contains(exchange.path, "-acl-lifecycle-lock-") && exchange.header.Get("If") != "" {
			ownerLocked++
		}
		if exchange.method == "DELETE" && strings.Contains(exchange.path, "-acl-lifecycle-") && firstDelete < 0 {
			firstDelete = i
		}
		if exchange.method == "UNLOCK" && firstDelete < 0 {
			lastUnlock = i
		}
		if exchange.method == "PROPFIND" && exchange.path == "/home/" && exchange.header.Get("Depth") == "1" {
			finalHome = i
		}
	}
	for _, method := range []string{"ACL", "COPY", "MOVE", "LOCK", "UNLOCK", "OPTIONS", "PROPFIND", "MKCOL", "PUT", "GET", "DELETE"} {
		if !methods[method] {
			t.Errorf("method %s was not exercised", method)
		}
	}
	if len(methods) != 11 {
		t.Errorf("methods = %v", methods)
	}
	if moveCount != 3 || copyCount != 2 {
		t.Errorf("MOVE/COPY counts = %d/%d", moveCount, copyCount)
	}
	if bobLocked != 2 || bobControls != 4 || ownerLocked != 2 {
		t.Errorf("locked/control ACL counts = %d/%d/%d", bobLocked, bobControls, ownerLocked)
	}
	for _, name := range []string{"acl", "ace", "principal", "href", "grant", "deny", "privilege", "read", "write-content", "write-acl", "write-properties", "bind", "unbind", "read-current-user-privilege-set", "lockinfo", "lockscope", "exclusive", "locktype", "write", "propfind", "prop", "current-user-principal", "supported-privilege-set", "acl-restrictions", "owner", "group", "resourcetype", "inherited-acl-set"} {
		if !names[davNamespace+" "+name] {
			t.Errorf("expanded XML name DAV:%s was not exercised", name)
		}
	}
	if firstDelete <= 0 || lastUnlock < 0 || lastUnlock > firstDelete || finalHome < firstDelete {
		t.Errorf("cleanup ordering firstDelete=%d lastUnlock=%d finalHome=%d", firstDelete, lastUnlock, finalHome)
	}
}

func strictACLLifecycleCheckDestination(t *testing.T, destination string) {
	t.Helper()
	parsed, err := url.Parse(destination)
	if err != nil || parsed.Scheme != "http" || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		t.Errorf("Destination = %q, err=%v", destination, err)
	}
}

func TestStrictACLLifecycleCompliantVariants(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name    string
		options strictACLLifecycleFakeOptions
		detail  string
	}{
		{name: "relative-hrefs", options: strictACLLifecycleFakeOptions{relative: true}, detail: "completed 7 applicable"},
		{name: "plain-creation", options: strictACLLifecycleFakeOptions{plainCreation: true}, detail: "completed 7 applicable"},
		{name: "move-undefined-markers", options: strictACLLifecycleFakeOptions{moveUndefinedMarker: true}, detail: "inherited and protected handling was not constrained"},
		{name: "lock-403", options: strictACLLifecycleFakeOptions{lockStatus: http.StatusForbidden}, detail: "refused with HTTP 403"},
		{name: "move-refused", options: strictACLLifecycleFakeOptions{moveRefused: true}, detail: "MOVE refused with HTTP 403"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			result, fake := runStrictACLLifecycleOptions(t, test.options)
			strictACLLifecycleExpectResult(t, result, harness.StatusPass, test.detail)
			strictACLLifecycleFakeClean(t, fake)
		})
	}
}

func TestStrictACLLifecycleSkipAndReduced(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name       string
		options    strictACLLifecycleFakeOptions
		status     harness.Status
		detail     string
		applicable int
	}{
		{name: "no-class-2", options: strictACLLifecycleFakeOptions{noClass2: true}, status: harness.StatusPass, detail: "Class 2", applicable: 5},
		{name: "copy-refused", options: strictACLLifecycleFakeOptions{copyRefused: true}, status: harness.StatusPass, detail: "COPY returned HTTP 403", applicable: 5},
		{name: "precontrol-refused", options: strictACLLifecycleFakeOptions{precontrolRefused: true}, status: harness.StatusPass, detail: "pre-lock ACL control returned HTTP 403", applicable: 5},
		{name: "copy-unstable", options: strictACLLifecycleFakeOptions{copyUnstable: true}, status: harness.StatusPass, detail: "individual creation ACL was unstable", applicable: 5},
		{name: "lock-refused", options: strictACLLifecycleFakeOptions{fault: "owner-lock-refused"}, status: harness.StatusPass, detail: "owner LOCK returned HTTP 403", applicable: 5},
		{name: "custom-acl-refused", options: strictACLLifecycleFakeOptions{fault: "custom-acl-refused"}, status: harness.StatusSkip, detail: "no ACL MOVE/COPY/LOCK profile was applicable"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			result, fake := runStrictACLLifecycleOptions(t, test.options)
			detail := test.detail
			if test.applicable > 0 {
				detail = fmt.Sprintf("completed %d applicable ACL MOVE/COPY/LOCK profiles", test.applicable)
			}
			strictACLLifecycleExpectResult(t, result, test.status, detail)
			if test.applicable > 0 && !strings.Contains(result.Detail, test.detail) {
				t.Fatalf("detail does not contain reduced-coverage marker %q", test.detail)
			}
			strictACLLifecycleFakeClean(t, fake)
		})
	}
}

func TestStrictACLLifecycleTargetedFailures(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name    string
		options strictACLLifecycleFakeOptions
		detail  string
	}{
		{name: "move-drop-mutable", options: strictACLLifecycleFakeOptions{profileFaultName: "move-file-new", profileFault: "move-drop-mutable"}, detail: "mutable ACE sequence differs"},
		{name: "move-reorder-mutable", options: strictACLLifecycleFakeOptions{profileFaultName: "move-collection-new", profileFault: "move-reorder-mutable"}, detail: "mutable ACE sequence differs"},
		{name: "move-mutate-refused", options: strictACLLifecycleFakeOptions{profileFaultName: "move-file-new", profileFault: "move-mutate-refused"}, detail: "changed after a refused or read-only operation"},
		{name: "move-mutate-success", options: strictACLLifecycleFakeOptions{profileFaultName: "move-file-existing", profileFault: "move-mutate-success"}, detail: "MOVE destination content differs"},
		{name: "move-status-500", options: strictACLLifecycleFakeOptions{profileFaultName: "move-file-new", profileFault: "move-status-500"}, detail: "want 201 or an unchanged 4xx refusal"},
		{name: "copy-clone-source", options: strictACLLifecycleFakeOptions{profileFaultName: "copy-file-new", profileFault: "copy-clone-source"}, detail: "full ACL sequence differs"},
		{name: "copy-drop-mutable", options: strictACLLifecycleFakeOptions{profileFaultName: "copy-collection-new", profileFault: "copy-drop-mutable"}, detail: "full ACL sequence differs"},
		{name: "copy-change-markers", options: strictACLLifecycleFakeOptions{profileFaultName: "copy-file-new", profileFault: "copy-change-markers"}, detail: "full ACL sequence differs"},
		{name: "copy-mutate-source", options: strictACLLifecycleFakeOptions{profileFaultName: "copy-file-new", profileFault: "copy-mutate-source"}, detail: "changed after a refused or read-only operation"},
		{name: "copy-status-500", options: strictACLLifecycleFakeOptions{profileFaultName: "copy-collection-new", profileFault: "copy-status-500"}, detail: "COPY returned HTTP 500, want 201"},
		{name: "nonowner-accept", options: strictACLLifecycleFakeOptions{profileFaultName: "lock-file", profileFault: "nonowner-accept"}, detail: "non-owner locked ACL was accepted"},
		{name: "nonowner-mutate", options: strictACLLifecycleFakeOptions{profileFaultName: "lock-collection", profileFault: "nonowner-mutate"}, detail: "changed after a refused or read-only operation"},
		{name: "owner-refused", options: strictACLLifecycleFakeOptions{profileFaultName: "lock-file", profileFault: "owner-refused"}, detail: "lock owner ACL returned HTTP 423"},
		{name: "owner-marker-mutation", options: strictACLLifecycleFakeOptions{profileFaultName: "lock-collection", profileFault: "owner-marker-mutation"}, detail: "accepted ACL does not exactly match"},
		{name: "post-unlock-refused", options: strictACLLifecycleFakeOptions{profileFaultName: "lock-file", profileFault: "post-unlock-refused"}, detail: "post-unlock second-user ACL returned HTTP 403"},
		{name: "precontrol-mutate", options: strictACLLifecycleFakeOptions{profileFaultName: "lock-file", profileFault: "precontrol-mutate"}, detail: "changed after a refused or read-only operation"},
		{name: "lock-refused-mutate", options: strictACLLifecycleFakeOptions{profileFaultName: "lock-collection", profileFault: "lock-refused-mutate"}, detail: "changed after a refused or read-only operation"},
		{name: "sentinel-mutation", options: strictACLLifecycleFakeOptions{fault: "sentinel-mutation"}, detail: "final sentinel returned HTTP 200 body"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			result, fake := runStrictACLLifecycleOptions(t, test.options)
			strictACLLifecycleExpectResult(t, result, harness.StatusFail, test.detail)
			strictACLLifecycleFakeClean(t, fake)
		})
	}
}

func strictACLLifecycleResidual(fake *strictACLLifecycleFake, kind string) bool {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	for path, resource := range fake.objects {
		switch kind {
		case "root":
			if resource.collection && strictACLLifecycleFakeDirectChild(path, "/home/") && strings.Contains(path, "-acl-lifecycle-") {
				return true
			}
		case "lock":
			if len(resource.locks) != 0 {
				return true
			}
		}
	}
	return false
}

func TestStrictACLLifecycleCleanupErrors(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name     string
		options  strictACLLifecycleFakeOptions
		detail   string
		residual string
	}{
		{name: "cleanup-refused", options: strictACLLifecycleFakeOptions{fault: "cleanup-refused"}, detail: "DELETE returned HTTP 403", residual: "root"},
		{name: "lock-cleanup-refused", options: strictACLLifecycleFakeOptions{fault: "lock-cleanup-refused"}, detail: "cleanup UNLOCK", residual: "lock"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			result, fake := runStrictACLLifecycleOptions(t, test.options)
			strictACLLifecycleExpectResult(t, result, harness.StatusError, test.detail)
			if !strictACLLifecycleResidual(fake, test.residual) {
				t.Fatalf("expected residual %s; status = %s, detail = %.2000s", test.residual, result.Status, result.Detail)
			}
			strictACLLifecycleFakeReset(fake)
			strictACLLifecycleFakeClean(t, fake)
		})
	}
}

func TestStrictACLLifecycleRegistration(t *testing.T) {
	t.Parallel()
	runner := harness.New(harness.Options{})
	registerACL(runner)
	matches := 0
	for _, group := range runner.Groups() {
		for _, registered := range group.Cases {
			if registered.ID != strictACLLifecycleCaseID {
				continue
			}
			matches++
			if registered.Group != "acl" || registered.Kind != harness.Positive || registered.RequiresFunc == nil || registered.Run == nil || strings.Join(registered.Requires, ",") != "acl" {
				t.Errorf("unexpected registration: %+v", registered)
			}
		}
	}
	if matches != 1 {
		t.Fatalf("registered %d 19c.11 cases, want one", matches)
	}
}

func TestStrictACLLifecycleRegistrationGating(t *testing.T) {
	t.Parallel()
	for _, gate := range []string{"acl-token", "acl-feature", "second-user"} {
		t.Run(gate, func(t *testing.T) {
			t.Parallel()
			fake := newStrictACLLifecycleFake(strictACLLifecycleFakeOptions{})
			features := strictACLLifecycleFeatures()
			switch gate {
			case "acl-token":
				delete(features.DAVTokens, "access-control")
				features.HasACL = false
			case "acl-feature":
				features.HasACL = false
			case "second-user":
				features.HasSecondUser = false
			}
			result := runStrictACLLifecycleCase(t, fake, features)
			strictACLLifecycleExpectResult(t, result, harness.StatusSkip, "not advertised")
			if strictACLLifecycleFakeCounters(fake)["total"] != 0 {
				t.Fatalf("gated case made requests: %+v", strictACLLifecycleFakeCounters(fake))
			}
			strictACLLifecycleFakeClean(t, fake)
		})
	}
}
