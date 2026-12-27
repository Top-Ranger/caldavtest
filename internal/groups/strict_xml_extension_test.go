package groups

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

func runStrictXMLExtensionCase(t *testing.T, fake *strictXMLExtensionFake) harness.Result {
	t.Helper()
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	cl, err := client.New(config.ClientConfig{Server: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	features := &discovery.Features{DAVTokens: map[string]bool{}, PlainHome: "/dav/", Allow: map[string]bool{}}
	runner := harness.New(harness.Options{
		Client: cl, Features: features, Results: &harness.Results{}, Seed: 33,
		FixturePrefixes: []string{"/dav/"}, Timeout: 30 * time.Second,
	})
	registerWebDAV(runner)
	results := runner.RunSelected(context.Background(), []string{strictXMLExtensionCaseID}).Snapshot()
	if len(results) != 1 {
		t.Fatalf("got %d results, want one", len(results))
	}
	return results[0]
}

func strictXMLExtensionCounters(total, mkcol, put, get, propfind, proppatch, delete int) strictXMLExtensionFakeCounters {
	return strictXMLExtensionFakeCounters{total: total, mkcol: mkcol, put: put, get: get, propfind: propfind, proppatch: proppatch, delete: delete}
}

func strictXMLExtensionFullCounters() strictXMLExtensionFakeCounters {
	return strictXMLExtensionCounters(65, 1, 3, 19, 30, 4, 8)
}

func strictXMLExtensionCheckSnapshot(t *testing.T, fake *strictXMLExtensionFake, want strictXMLExtensionFakeCounters, nodes int) {
	t.Helper()
	snapshot := fake.snapshot()
	if snapshot.counters != want {
		t.Errorf("counters = %+v, want %+v", snapshot.counters, want)
	}
	if snapshot.nodes != nodes {
		t.Errorf("residual nodes = %d, want %d", snapshot.nodes, nodes)
	}
	if !snapshot.baseline {
		t.Errorf("unrelated baseline changed")
	}
}

func strictXMLExtensionCheckWire(t *testing.T, fake *strictXMLExtensionFake) {
	t.Helper()
	fake.mu.Lock()
	defer fake.mu.Unlock()
	expected := map[string]int{
		"baseline": 1, "command-extensions": 1, "propfind-extensions": 1, "propname-extension": 1,
		"empty-after-extension": 1, "processing-instruction": 1, "dynamic-dtd": 1,
		"illegal-before": 1, "illegal-displayname": 1, "illegal-after": 1, "response-value-final": 1,
	}
	actual := map[string]int{}
	entityPut := 0
	for _, request := range fake.requests {
		probe := strictXMLExtensionFakeProbe(request.body)
		if probe != "" {
			actual[probe]++
		}
		switch probe {
		case "command-extensions":
			for _, fragment := range []string{"<X:command-extension>", "<D:remove>", "contaminated", "before<Y:child", "after<X:wrapper>", "<X:empty></X:empty>", "<X:empty-self/>"} {
				if !strings.Contains(request.body, fragment) {
					t.Errorf("command request omitted %q", fragment)
				}
			}
		case "propfind-extensions":
			for _, fragment := range []string{"<D:allprop><D:displayname/></D:allprop>", "<X:command-extension>", "X:command-attr=\"ignore\"", "<D:resourcetype></D:resourcetype>"} {
				if !strings.Contains(request.body, fragment) {
					t.Errorf("PROPFIND request omitted %q", fragment)
				}
			}
		case "dynamic-dtd":
			if !strings.Contains(request.body, "<!DOCTYPE D:propfind") || !strings.Contains(request.body, "<!ELEMENT D:propfind EMPTY>") {
				t.Errorf("dynamic DTD request was not pinned: %q", request.body)
			}
		}
		if request.method == "PUT" && strings.HasSuffix(request.path, "/entity.xml") {
			entityPut++
			for _, fragment := range []string{"<D:propfind><D:allprop/></D:propfind>", "before<D:propfind>", "<X:empty></X:empty>", "<X:empty-self/>after"} {
				if !strings.Contains(request.body, fragment) {
					t.Errorf("XML entity request omitted %q", fragment)
				}
			}
		}
	}
	for probe, want := range expected {
		if actual[probe] != want {
			t.Errorf("probe %s count = %d, want %d", probe, actual[probe], want)
		}
	}
	if len(actual) != len(expected) || entityPut != 1 {
		t.Errorf("probe count/entity PUT = %d/%d, want %d/1", len(actual), entityPut, len(expected))
	}
}

func TestStrictXMLExtensionCompliantDefault(t *testing.T) {
	fake := newStrictXMLExtensionFake("default")
	result := runStrictXMLExtensionCase(t, fake)
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s, want PASS: %s", result.Status, result.Detail)
	}
	for _, summary := range []string{"completed XML extension and DTD matrix with 9 scenarios", "processing instruction was ignored", "dynamic DTD was not validated"} {
		if !strings.Contains(result.Detail, summary) {
			t.Errorf("detail omitted %q: %s", summary, result.Detail)
		}
	}
	strictXMLExtensionCheckSnapshot(t, fake, strictXMLExtensionFullCounters(), 0)
	strictXMLExtensionCheckWire(t, fake)
}

func TestStrictXMLExtensionCompliantVariants(t *testing.T) {
	for _, test := range []struct {
		fault   string
		summary string
		want    strictXMLExtensionFakeCounters
	}{
		{fault: "response-extensions", summary: "unexpected DAV:displayname value content was ignored", want: strictXMLExtensionFullCounters()},
		{fault: "response-dtd", summary: "completed XML extension and DTD matrix with 9 scenarios", want: strictXMLExtensionFullCounters()},
		{fault: "pi-rejected", summary: "SHOULD: processing instruction was rejected with HTTP 400", want: strictXMLExtensionFullCounters()},
		{fault: "dynamic-dtd-refused", summary: "reduced coverage: request DTD was refused with HTTP 403", want: strictXMLExtensionFullCounters()},
		{fault: "entity-xml-refused", summary: "reduced coverage: XML entity PUT returned HTTP 415", want: strictXMLExtensionCounters(64, 1, 3, 18, 30, 4, 8)},
	} {
		t.Run(test.fault, func(t *testing.T) {
			fake := newStrictXMLExtensionFake(test.fault)
			result := runStrictXMLExtensionCase(t, fake)
			if result.Status != harness.StatusPass {
				t.Fatalf("status = %s, want PASS: %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.summary) {
				t.Errorf("detail omitted %q: %s", test.summary, result.Detail)
			}
			strictXMLExtensionCheckSnapshot(t, fake, test.want, 0)
			fake.mu.Lock()
			dtdResponses, extensionResponses := fake.dtdResponses, fake.extensionResponses
			fake.mu.Unlock()
			if test.fault == "response-dtd" && dtdResponses == 0 {
				t.Errorf("response DTD variant emitted no DTD declarations")
			}
			if test.fault == "response-extensions" && extensionResponses == 0 {
				t.Errorf("response extension variant emitted no extensions")
			}
		})
	}
}

func TestStrictXMLExtensionSkip(t *testing.T) {
	for _, test := range []struct {
		fault string
		want  strictXMLExtensionFakeCounters
	}{
		{fault: "root-mkcol-refused", want: strictXMLExtensionCounters(1, 1, 0, 0, 0, 0, 0)},
		{fault: "sentinel-put-refused", want: strictXMLExtensionCounters(6, 1, 1, 2, 0, 0, 2)},
	} {
		t.Run(test.fault, func(t *testing.T) {
			fake := newStrictXMLExtensionFake(test.fault)
			result := runStrictXMLExtensionCase(t, fake)
			if result.Status != harness.StatusSkip {
				t.Fatalf("status = %s, want SKIP: %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, "fixture unsupported by server") {
				t.Errorf("detail omitted fixture refusal: %s", result.Detail)
			}
			strictXMLExtensionCheckSnapshot(t, fake, test.want, 0)
		})
	}
}

func TestStrictXMLExtensionTargetedFailures(t *testing.T) {
	for _, test := range []struct {
		fault  string
		detail string
		want   strictXMLExtensionFakeCounters
	}{
		{fault: "command-extension-processed", detail: "command extension changed X:marker", want: strictXMLExtensionCounters(26, 1, 2, 8, 6, 3, 6)},
		{fault: "dead-attribute-dropped", detail: "dead property XML changed", want: strictXMLExtensionCounters(26, 1, 2, 8, 6, 3, 6)},
		{fault: "dead-xml-dropped-child", detail: "dead property XML changed", want: strictXMLExtensionCounters(26, 1, 2, 8, 6, 3, 6)},
		{fault: "propfind-extension-processed", detail: "processed unexpected elements or their children", want: strictXMLExtensionCounters(27, 1, 2, 8, 7, 3, 6)},
		{fault: "propfind-hard-dtd", detail: "propfind-extensions returned HTTP 400", want: strictXMLExtensionCounters(27, 1, 2, 8, 7, 3, 6)},
		{fault: "propname-filtered", detail: "propname-extension omitted marker", want: strictXMLExtensionCounters(28, 1, 2, 8, 8, 3, 6)},
		{fault: "empty-extension-accepted", detail: "empty-after-extension returned HTTP 207", want: strictXMLExtensionCounters(32, 1, 2, 9, 11, 3, 6)},
		{fault: "illegal-displayname-accepted", detail: "illegal-displayname propstats do not consistently reject", want: strictXMLExtensionCounters(54, 1, 2, 15, 26, 4, 6)},
		{fault: "illegal-displayname-mutates", detail: "illegal-displayname changed DAV:displayname", want: strictXMLExtensionCounters(58, 1, 2, 16, 29, 4, 6)},
		{fault: "entity-child-stripped", detail: "xml-entity GET returned HTTP 200 with changed XML entity body", want: strictXMLExtensionCounters(64, 1, 3, 19, 29, 4, 8)},
		{fault: "response-value-contaminated", detail: "response-value changed DAV:displayname", want: strictXMLExtensionFullCounters()},
		{fault: "rejection-mutates", detail: "empty-after-extension changed state", want: strictXMLExtensionCounters(35, 1, 2, 10, 13, 3, 6)},
	} {
		t.Run(test.fault, func(t *testing.T) {
			fake := newStrictXMLExtensionFake(test.fault)
			result := runStrictXMLExtensionCase(t, fake)
			if result.Status != harness.StatusFail {
				t.Fatalf("status = %s, want FAIL: %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail omitted %q: %s", test.detail, result.Detail)
			}
			if !strings.HasPrefix(result.Detail, "1 assertion(s) failed:") {
				t.Errorf("targeted failure does not have exactly one assertion: %s", result.Detail)
			}
			strictXMLExtensionCheckSnapshot(t, fake, test.want, 0)
		})
	}
}

func TestStrictXMLExtensionCleanupErrors(t *testing.T) {
	for _, test := range []struct {
		fault  string
		detail string
		want   strictXMLExtensionFakeCounters
	}{
		{fault: "cleanup-refused", detail: "cleanup DELETE", want: strictXMLExtensionCounters(65, 1, 3, 15, 34, 4, 8)},
		{fault: "cleanup-hidden-residual", detail: "remains after DELETE: GET 200 PROPFIND 207", want: strictXMLExtensionCounters(73, 1, 3, 19, 38, 4, 8)},
	} {
		t.Run(test.fault, func(t *testing.T) {
			fake := newStrictXMLExtensionFake(test.fault)
			result := runStrictXMLExtensionCase(t, fake)
			if result.Status != harness.StatusError {
				t.Fatalf("status = %s, want ERROR: %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, test.detail) {
				t.Errorf("detail omitted %q: %s", test.detail, result.Detail)
			}
			strictXMLExtensionCheckSnapshot(t, fake, test.want, 4)
		})
	}
}

func TestStrictXMLExtensionCanonicalReference(t *testing.T) {
	canonical, err := strictXMLExtensionExpectedDead()
	if err != nil {
		t.Fatal(err)
	}
	ordered := []string{"before", "child-text", "after", "dead-child", "grand"}
	position := -1
	for _, fragment := range ordered {
		next := strings.Index(canonical, fragment)
		if next <= position {
			t.Fatalf("canonical mixed-content order is wrong at %q: %s", fragment, canonical)
		}
		position = next
	}
	for _, fragment := range []string{`"attr"="root"`, `plain`, `"attr"="child"`, "empty", "empty-self"} {
		if !strings.Contains(canonical, fragment) {
			t.Errorf("canonical dead XML omitted %q", fragment)
		}
	}
	original, err := strictXMLExtensionParse([]byte(`<D:wrapper xmlns:D="DAV:">` + strictXMLExtensionDeadProperty() + `</D:wrapper>`))
	if err != nil {
		t.Fatal(err)
	}
	dead := strictXMLExtensionFirst(original, testNamespace, "dead")
	equivalent := strings.Replace(strictXMLExtensionDeadProperty(), "<X:empty></X:empty>", "<X:empty/>", 1)
	equivalent = strings.Replace(equivalent, "<X:empty-self/>", "<X:empty-self></X:empty-self>", 1)
	other, err := strictXMLExtensionParse([]byte(`<D:wrapper xmlns:D="DAV:">` + equivalent + `</D:wrapper>`))
	if err != nil {
		t.Fatal(err)
	}
	if strictXMLExtensionCanonical(dead) != strictXMLExtensionCanonical(strictXMLExtensionFirst(other, testNamespace, "dead")) {
		t.Errorf("expanded and self-closing empty elements differ canonically")
	}
	mutated := strings.Replace(strictXMLExtensionDeadProperty(), "<Y:grandchild>grand</Y:grandchild>", "", 1)
	other, err = strictXMLExtensionParse([]byte(`<D:wrapper xmlns:D="DAV:">` + mutated + `</D:wrapper>`))
	if err != nil {
		t.Fatal(err)
	}
	if strictXMLExtensionCanonical(dead) == strictXMLExtensionCanonical(strictXMLExtensionFirst(other, testNamespace, "dead")) {
		t.Errorf("dead-child loss was not detected")
	}
	value, err := strictXMLExtensionParse([]byte(`<D:displayname xmlns:D="DAV:" xmlns:X="` + testNamespace + `">fixture<X:child>contaminate</X:child></D:displayname>`))
	if err != nil {
		t.Fatal(err)
	}
	if strictXMLExtensionText(value) != "fixture" || !strictXMLExtensionHasChild(value) {
		t.Errorf("property-value extension handling = %q/%t", strictXMLExtensionText(value), strictXMLExtensionHasChild(value))
	}
}

func TestStrictXMLExtensionPropertyRejectedReference(t *testing.T) {
	for _, test := range []struct {
		statuses []string
		want     bool
	}{
		{statuses: []string{"HTTP/1.1 403 Forbidden", "HTTP/1.1 422 Unprocessable Entity"}, want: true},
		{statuses: []string{"HTTP/1.1 403 Forbidden", "HTTP/1.1 200 OK"}, want: false},
	} {
		var body strings.Builder
		body.WriteString(`<D:multistatus xmlns:D="DAV:"><D:response><D:href>/target</D:href>`)
		for _, status := range test.statuses {
			body.WriteString(`<D:propstat><D:prop><D:displayname/></D:prop><D:status>` + status + `</D:status></D:propstat>`)
		}
		body.WriteString(`</D:response></D:multistatus>`)
		root, err := strictXMLExtensionParse([]byte(body.String()))
		if err != nil {
			t.Fatal(err)
		}
		response := strictXMLExtensionResponse(root, "target")
		if got := strictXMLExtensionPropertyRejected(response, davNamespace, "displayname"); got != test.want {
			t.Errorf("statuses %v rejection = %t, want %t", test.statuses, got, test.want)
		}
	}
}

func TestStrictXMLExtensionRegistration(t *testing.T) {
	runner := harness.New(harness.Options{Features: &discovery.Features{DAVTokens: map[string]bool{}}})
	registerWebDAV(runner)
	found := 0
	for _, group := range runner.Groups() {
		for _, testCase := range group.Cases {
			if testCase.ID != strictXMLExtensionCaseID {
				continue
			}
			found++
			if testCase.Group != "webdav-core" || testCase.Kind != harness.Positive || testCase.Run == nil {
				t.Errorf("registration = %+v", testCase)
			}
		}
	}
	if found != 1 {
		t.Errorf("registered %d cases, want exactly one", found)
	}
}
