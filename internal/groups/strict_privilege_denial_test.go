package groups

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

func strictPrivilegeDenialFeatures() *discovery.Features {
	return &discovery.Features{
		DAVTokens: map[string]bool{"access-control": true}, HasACL: true, HasSecondUser: true,
		CurrentPrincipal: "/principals/alice/", PlainHome: "/home/",
	}
}

var strictPrivilegeDenialTestSlots = make(chan struct{}, 16)

func runStrictPrivilegeDenialCase(t *testing.T, fake *strictPrivilegeFake, features *discovery.Features, profiles ...strictPrivilegeProfile) harness.Result {
	t.Helper()
	strictPrivilegeDenialTestSlots <- struct{}{}
	defer func() { <-strictPrivilegeDenialTestSlots }()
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
	if len(profiles) == 0 {
		registerACL(runner)
	} else {
		runner.Register(harness.Group{Name: "acl", Cases: []harness.Case{{
			ID: strictPrivilegeDenialCaseID, Group: "acl", Kind: harness.Negative,
			Run: func(ctx context.Context, t *harness.T) error {
				return strictPrivilegeDenialRunProfiles(ctx, t, profiles)
			},
		}}})
	}
	results := runner.RunSelected(context.Background(), []string{strictPrivilegeDenialCaseID}).Snapshot()
	if len(results) != 1 {
		t.Fatalf("got %d results, want one", len(results))
	}
	return results[0]
}

func strictPrivilegeDenialExpectResult(t *testing.T, result harness.Result, status harness.Status, detail string) {
	t.Helper()
	if result.Status != status || detail != "" && !strings.Contains(result.Detail, detail) {
		t.Fatalf("status = %s, detail = %s; want status %s containing %q", result.Status, result.Detail, status, detail)
	}
}

func runStrictPrivilegeDenialOptions(t *testing.T, options strictPrivilegeFakeOptions, profiles ...strictPrivilegeProfile) (harness.Result, *strictPrivilegeFake) {
	t.Helper()
	fake := newStrictPrivilegeFake(options)
	result := runStrictPrivilegeDenialCase(t, fake, strictPrivilegeDenialFeatures(), profiles...)
	strictPrivilegeDenialCheckCounters(t, fake)
	return result, fake
}

func TestStrictPrivilegeDenialCompliantDefault(t *testing.T) {
	t.Parallel()
	result, fake := runStrictPrivilegeDenialOptions(t, strictPrivilegeFakeOptions{})
	strictPrivilegeDenialExpectResult(t, result, harness.StatusPass, "completed 36 applicable method privilege-denial profiles")
	strictPrivilegeDenialCheckWire(t, fake)
	strictPrivilegeFakeClean(t, fake)
}

func TestStrictPrivilegeDenialCompliantVariants(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name    string
		options strictPrivilegeFakeOptions
	}{
		{name: "absolute-path-hrefs", options: strictPrivilegeFakeOptions{relative: true}},
		{name: "existence-hiding-404", options: strictPrivilegeFakeOptions{hide404: true}},
		{name: "all-violations", options: strictPrivilegeFakeOptions{allViolations: true}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			result, fake := runStrictPrivilegeDenialOptions(t, test.options)
			strictPrivilegeDenialExpectResult(t, result, harness.StatusPass, "completed 36 applicable")
			strictPrivilegeFakeClean(t, fake)
		})
	}
}

func TestStrictPrivilegeDenialSkipAndReduced(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name       string
		options    strictPrivilegeFakeOptions
		status     harness.Status
		detail     string
		applicable int
	}{
		{name: "abstract-privileges", options: strictPrivilegeFakeOptions{abstractPrivileges: true}, status: harness.StatusPass, detail: "propfind-read-acl", applicable: 34},
		{name: "no-class-2", options: strictPrivilegeFakeOptions{noClass2: true}, status: harness.StatusPass, detail: "lock-existing-write-content", applicable: 33},
		{name: "no-deltav", options: strictPrivilegeFakeOptions{noDeltaV: true}, status: harness.StatusPass, detail: "checkout-write-properties", applicable: 28},
		{name: "no-reports", options: strictPrivilegeFakeOptions{noReports: true}, status: harness.StatusPass, detail: "report-target-read", applicable: 33},
		{name: "no-workspace", options: strictPrivilegeFakeOptions{noWorkspace: true}, status: harness.StatusPass, detail: "mkworkspace-write-content", applicable: 35},
		{name: "no-activity", options: strictPrivilegeFakeOptions{noActivity: true}, status: harness.StatusPass, detail: "mkactivity-write-content", applicable: 35},
		{name: "no-merge", options: strictPrivilegeFakeOptions{noMerge: true}, status: harness.StatusPass, detail: "merge-write-content", applicable: 35},
		{name: "no-baseline", options: strictPrivilegeFakeOptions{noBaseline: true}, status: harness.StatusPass, detail: "baseline-control-write-properties", applicable: 34},
		{name: "grant-only", options: strictPrivilegeFakeOptions{grantOnly: true}, status: harness.StatusSkip, detail: "no method privilege-denial profile was applicable"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			result, fake := runStrictPrivilegeDenialOptions(t, test.options)
			detail := test.detail
			if test.applicable > 0 {
				detail = fmt.Sprintf("completed %d applicable method privilege-denial profiles", test.applicable)
			}
			strictPrivilegeDenialExpectResult(t, result, test.status, detail)
			if test.applicable > 0 && !strings.Contains(result.Detail, test.detail) {
				t.Fatalf("detail does not contain reduced-coverage marker %q", test.detail)
			}
			strictPrivilegeFakeClean(t, fake)
		})
	}
}

func TestStrictPrivilegeDenialAcceptedOperationsFail(t *testing.T) {
	t.Parallel()
	for _, profile := range strictPrivilegeDenialProfiles {
		t.Run(profile.name, func(t *testing.T) {
			t.Parallel()
			result, fake := runStrictPrivilegeDenialOptions(t, strictPrivilegeFakeOptions{profileFaultName: profile.name, profileFault: "accept"}, profile)
			strictPrivilegeDenialExpectResult(t, result, harness.StatusFail, "19c.10 "+profile.name)
			strictPrivilegeFakeClean(t, fake)
		})
	}
}

func TestStrictPrivilegeDenialTargetedFailures(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name    string
		options strictPrivilegeFakeOptions
		detail  string
	}{
		{name: "wrong-resource", options: strictPrivilegeFakeOptions{profileFaultName: "get-read", profileFault: "wrong-resource"}, detail: "unrelated pair"},
		{name: "wrong-privilege", options: strictPrivilegeFakeOptions{profileFaultName: "get-read", profileFault: "wrong-privilege"}, detail: "unrelated pair"},
		{name: "missing-error", options: strictPrivilegeFakeOptions{profileFaultName: "get-read", profileFault: "missing-error"}, detail: "malformed DAV:error XML"},
		{name: "malformed-error", options: strictPrivilegeFakeOptions{profileFaultName: "get-read", profileFault: "malformed"}, detail: "malformed DAV:error XML"},
		{name: "wrong-root", options: strictPrivilegeFakeOptions{profileFaultName: "get-read", profileFault: "wrong-root"}, detail: "response root is not DAV:error"},
		{name: "duplicate-error", options: strictPrivilegeFakeOptions{profileFaultName: "get-read", profileFault: "duplicate-error"}, detail: "2 direct DAV:need-privileges"},
		{name: "nested-error", options: strictPrivilegeFakeOptions{profileFaultName: "get-read", profileFault: "nested-error"}, detail: "0 direct DAV:need-privileges"},
		{name: "duplicate-resource", options: strictPrivilegeFakeOptions{profileFaultName: "get-read", profileFault: "duplicate-resource"}, detail: "duplicate need-privileges pair"},
		{name: "missing-href", options: strictPrivilegeFakeOptions{profileFaultName: "get-read", profileFault: "missing-href"}, detail: "requires one nonempty href"},
		{name: "missing-privilege", options: strictPrivilegeFakeOptions{profileFaultName: "get-read", profileFault: "missing-privilege"}, detail: "DAV:resource has 1 children"},
		{name: "empty-resources", options: strictPrivilegeFakeOptions{profileFaultName: "get-read", profileFault: "empty-resources"}, detail: "contains no DAV:resource"},
		{name: "status-200", options: strictPrivilegeFakeOptions{profileFaultName: "get-read", profileFault: "status-200"}, detail: "returned HTTP 200"},
		{name: "wrong-status", options: strictPrivilegeFakeOptions{errorStatus: http.StatusConflict}, detail: "returned HTTP 409"},
		{name: "protected-leak", options: strictPrivilegeFakeOptions{profileFaultName: "get-read", profileFault: "leak"}, detail: "exposed protected fixture marker"},
		{name: "state-mutation", options: strictPrivilegeFakeOptions{profileFaultName: "get-read", profileFault: "mutate"}, detail: "snapshot resource"},
		{name: "accepted-mutation", options: strictPrivilegeFakeOptions{profileFaultName: "get-read", profileFault: "accept-mutate"}, detail: "snapshot resource"},
		{name: "sentinel-mutation", options: strictPrivilegeFakeOptions{profileFaultName: "get-read", profileFault: "sentinel-mutation"}, detail: "final sentinel"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			result, fake := runStrictPrivilegeDenialOptions(t, test.options)
			strictPrivilegeDenialExpectResult(t, result, harness.StatusFail, test.detail)
			strictPrivilegeFakeClean(t, fake)
		})
	}
}

func strictPrivilegeDenialCheckWire(t *testing.T, fake *strictPrivilegeFake) {
	t.Helper()
	found := map[string]bool{}
	methods := map[string]bool{}
	rootPath := ""
	rootDelete := -1
	historyDelete := -1
	versionAbsence := -1
	finalHome := -1
	copyMoveProbes := 0
	unlockProbes := 0
	for index, exchange := range strictPrivilegeFakeExchanges(fake) {
		methods[exchange.method] = true
		for name := range strictVersionLifecycleWireNames(exchange.body) {
			found[name] = true
		}
		if exchange.method == "MKCOL" && rootPath == "" && strings.Contains(exchange.path, "-privilege-denial-") {
			rootPath = exchange.path
		}
		if exchange.method == "DELETE" && exchange.path == rootPath && rootDelete < 0 {
			rootDelete = index
		}
		if exchange.method == "DELETE" && strings.HasPrefix(exchange.path, "/history/") && historyDelete < 0 {
			historyDelete = index
		}
		if exchange.method == "GET" && strings.HasPrefix(exchange.path, "/history/") && historyDelete >= 0 && index > historyDelete && versionAbsence < 0 {
			versionAbsence = index
		}
		if exchange.method == "PROPFIND" && (exchange.path == "/home" || exchange.path == "/home/") && exchange.header.Get("Depth") == "1" {
			finalHome = index
		}
		if exchange.method == "PROPFIND" && strings.HasPrefix(exchange.path, "/history/") && exchange.header.Get("Depth") != "0" {
			t.Errorf("history PROPFIND %s Depth = %q, want 0", exchange.path, exchange.header.Get("Depth"))
		}
		switch exchange.method {
		case "VERSION-CONTROL", "CHECKOUT", "CHECKIN", "BASELINE-CONTROL", "MKWORKSPACE", "MKACTIVITY":
			if len(exchange.body) != 0 {
				t.Errorf("%s body = %q, want empty", exchange.method, exchange.body)
			}
		}
		if exchange.user == "bob" && (exchange.method == "COPY" || exchange.method == "MOVE") {
			copyMoveProbes++
			wantOverwrite := "F"
			wantDepth := "0"
			if exchange.method == "MOVE" {
				wantDepth = "infinity"
			}
			if strings.Contains(exchange.path, "existing") {
				wantOverwrite = "T"
			}
			if exchange.header.Get("Overwrite") != wantOverwrite || exchange.header.Get("Depth") != wantDepth || strictPrivilegeFakeDestination(&http.Request{Header: exchange.header}) == "" {
				t.Errorf("%s %s Overwrite/Depth/Destination = %q/%q/%q, want %q/%q/nonempty", exchange.method, exchange.path, exchange.header.Get("Overwrite"), exchange.header.Get("Depth"), exchange.header.Get("Destination"), wantOverwrite, wantDepth)
			}
		}
		if exchange.user == "bob" && exchange.method == "UNLOCK" {
			unlockProbes++
			if !strings.Contains(exchange.path, "unlock-nonowner-unlock") || strictClass2HeaderToken(exchange.header.Get("Lock-Token")) == "" {
				t.Errorf("non-owner UNLOCK %s Lock-Token = %q", exchange.path, exchange.header.Get("Lock-Token"))
			}
		}
	}
	expectedMethods := []string{"GET", "HEAD", "OPTIONS", "PUT", "PROPPATCH", "ACL", "PROPFIND", "COPY", "MOVE", "DELETE", "LOCK", "UNLOCK", "MKCOL", "CHECKOUT", "CHECKIN", "REPORT", "VERSION-CONTROL", "MERGE", "MKWORKSPACE", "BASELINE-CONTROL", "MKACTIVITY"}
	if len(methods) != len(expectedMethods) {
		t.Errorf("wire methods = %+v", methods)
	}
	for _, method := range expectedMethods {
		if !methods[method] {
			t.Errorf("wire requests did not include %s", method)
		}
	}
	expectedNames := []string{
		davNamespace + " options", davNamespace + " workspace-collection-set", davNamespace + " activity-collection-set",
		davNamespace + " acl", davNamespace + " ace", davNamespace + " principal", davNamespace + " grant", davNamespace + " deny", davNamespace + " privilege",
		davNamespace + " propertyupdate", davNamespace + " propfind", davNamespace + " prop", davNamespace + " displayname", davNamespace + " current-user-privilege-set",
		davNamespace + " resourcetype", davNamespace + " lockdiscovery", davNamespace + " checked-in", davNamespace + " checked-out", davNamespace + " version-history",
		davNamespace + " version-controlled-configuration", davNamespace + " supported-report-set", davNamespace + " merge-set", davNamespace + " auto-merge-set",
		davNamespace + " lockinfo", davNamespace + " lockscope", davNamespace + " exclusive", davNamespace + " locktype", davNamespace + " write",
		davNamespace + " expand-property", davNamespace + " property", davNamespace + " merge", davNamespace + " source", davNamespace + " no-auto-merge",
		testNamespace + " color", testNamespace + " report-link",
	}
	for _, name := range expectedNames {
		if !found[name] {
			t.Errorf("wire requests did not include %s", name)
		}
	}
	if copyMoveProbes != 10 || unlockProbes != 1 {
		t.Errorf("COPY/MOVE probes = %d, non-owner UNLOCK probes = %d; want 10/1", copyMoveProbes, unlockProbes)
	}
	if rootPath == "" || rootDelete < 0 || historyDelete <= rootDelete || versionAbsence <= historyDelete || finalHome <= versionAbsence {
		t.Errorf("cleanup order root = %q/%d, history = %d, version GET = %d, final home = %d", rootPath, rootDelete, historyDelete, versionAbsence, finalHome)
	}
}

func TestStrictPrivilegeDenialRegistration(t *testing.T) {
	t.Parallel()
	runner := harness.New(harness.Options{})
	registerACL(runner)
	matches := 0
	for _, group := range runner.Groups() {
		for _, registered := range group.Cases {
			if registered.ID != strictPrivilegeDenialCaseID {
				continue
			}
			matches++
			if registered.Group != "acl" || registered.Kind != harness.Negative || registered.RequiresFunc == nil || registered.Run == nil || strings.Join(registered.Requires, ",") != "acl" {
				t.Errorf("unexpected registration: %+v", registered)
			}
		}
	}
	if matches != 1 {
		t.Fatalf("registered %d 19c.10 cases, want one", matches)
	}
}

func TestStrictPrivilegeDenialRegistrationGating(t *testing.T) {
	t.Parallel()
	for _, gate := range []string{"acl-token", "acl-feature", "second-user"} {
		t.Run(gate, func(t *testing.T) {
			t.Parallel()
			fake := newStrictPrivilegeFake(strictPrivilegeFakeOptions{})
			features := strictPrivilegeDenialFeatures()
			switch gate {
			case "acl-token":
				delete(features.DAVTokens, "access-control")
				features.HasACL = false
			case "acl-feature":
				features.HasACL = false
			case "second-user":
				features.HasSecondUser = false
			}
			result := runStrictPrivilegeDenialCase(t, fake, features)
			strictPrivilegeDenialExpectResult(t, result, harness.StatusSkip, "not advertised")
			if strictPrivilegeFakeCounters(fake)["total"] != 0 {
				t.Fatalf("gated case made requests: %+v", strictPrivilegeFakeCounters(fake))
			}
			strictPrivilegeFakeClean(t, fake)
		})
	}
}

func strictPrivilegeDenialResidual(fake *strictPrivilegeFake, kind string) bool {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	for path, resource := range fake.objects {
		switch kind {
		case "root":
			if resource.collection && strictPrivilegeFakeDirectChild(path, "/home/") && strings.Contains(path, "-privilege-denial-") {
				return true
			}
		case "history":
			if resource.history {
				return true
			}
		case "version":
			if resource.version {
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

func strictPrivilegeDenialProfileNamed(t *testing.T, name string) strictPrivilegeProfile {
	t.Helper()
	for _, profile := range strictPrivilegeDenialProfiles {
		if profile.name == name {
			return profile
		}
	}
	t.Fatalf("unknown profile %q", name)
	return strictPrivilegeProfile{}
}

func TestStrictPrivilegeDenialCleanupErrors(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name     string
		options  strictPrivilegeFakeOptions
		profile  string
		detail   string
		residual string
	}{
		{name: "cleanup-refused", options: strictPrivilegeFakeOptions{fault: "cleanup-refused"}, profile: "get-read", detail: "DELETE returned HTTP 403", residual: "root"},
		{name: "history-delete-refused", options: strictPrivilegeFakeOptions{fault: "history-delete-refused"}, profile: "checkout-write-properties", detail: "DELETE returned HTTP 403", residual: "history"},
		{name: "residual-version", options: strictPrivilegeFakeOptions{fault: "residual-version"}, profile: "checkout-write-properties", detail: "GET returned HTTP 200, want 404", residual: "version"},
		{name: "lock-cleanup-refused", options: strictPrivilegeFakeOptions{fault: "lock-cleanup-refused"}, profile: "unlock-nonowner-unlock", detail: "cleanup UNLOCK", residual: "lock"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			result, fake := runStrictPrivilegeDenialOptions(t, test.options, strictPrivilegeDenialProfileNamed(t, test.profile))
			strictPrivilegeDenialExpectResult(t, result, harness.StatusError, test.detail)
			if !strictPrivilegeDenialResidual(fake, test.residual) {
				t.Fatalf("expected residual %s was not present; status = %s, detail = %.2000s", test.residual, result.Status, result.Detail)
			}
			strictPrivilegeFakeReset(fake)
			strictPrivilegeFakeClean(t, fake)
		})
	}
}
