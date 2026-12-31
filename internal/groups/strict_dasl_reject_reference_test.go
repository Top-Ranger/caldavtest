package groups

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

func strictDASLRejectReferenceDescendant(node *strictXMLNode, space, local string) *strictXMLNode {
	if node == nil {
		return nil
	}
	if node.Name.Space == space && node.Name.Local == local {
		return node
	}
	for _, child := range node.Children {
		if found := strictDASLRejectReferenceDescendant(child, space, local); found != nil {
			return found
		}
	}
	return nil
}

func strictDASLRejectReferenceValue(t *testing.T, local, value string) strictDASLValue {
	t.Helper()
	node, err := strictParseXML([]byte(`<D:` + local + ` xmlns:D="DAV:">` + xmlEsc(value) + `</D:` + local + `>`))
	if err != nil {
		t.Fatal(err)
	}
	return strictDASLValue{status: http.StatusOK, node: node}
}

func strictDASLRejectReferenceClient(t *testing.T) *client.Client {
	t.Helper()
	cl, err := client.New(config.ClientConfig{Server: "http://example.test", User: "alice", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	return cl
}

func strictDASLRejectReferenceResponse(probe strictDASLRejectProbe, body string) *client.Response {
	return &client.Response{Status: http.StatusMultiStatus, Body: []byte(body), URL: &url.URL{Scheme: "http", Host: "example.test", Path: probe.root}}
}

func strictDASLRejectReferenceMember(href, value string, status int) string {
	return `<D:response><D:href>` + xmlEsc(href) + `</D:href><D:propstat><D:prop><D:getcontentlength>` + xmlEsc(value) + `</D:getcontentlength></D:prop><D:status>` + fmt.Sprintf("HTTP/1.1 %d %s", status, http.StatusText(status)) + `</D:status></D:propstat></D:response>`
}

func strictDASLRejectReferenceMultistatus(responses ...string) string {
	return `<D:multistatus xmlns:D="DAV:">` + strings.Join(responses, "") + `</D:multistatus>`
}

func strictDASLRejectReferenceProbe() strictDASLRejectProbe {
	return strictDASLRejectProbe{root: "/dav/root/", property: strictDASLRejectProperty("getcontentlength")}
}

func strictDASLRejectReferenceBaselines(t *testing.T) map[string]strictDASLValue {
	t.Helper()
	return map[string]strictDASLValue{
		"/dav/root/one.txt":   strictDASLRejectReferenceValue(t, "getcontentlength", "1"),
		"/dav/root/three.txt": strictDASLRejectReferenceValue(t, "getcontentlength", "3"),
	}
}

func TestStrictDASLRejectReferenceStatusHelpers(t *testing.T) {
	for _, test := range []struct {
		status int
		want   bool
	}{
		{status: 200, want: false}, {status: 201, want: false}, {status: 204, want: false}, {status: 207, want: false},
		{status: 302, want: true}, {status: 400, want: true}, {status: 422, want: true}, {status: 500, want: true},
	} {
		response := &client.Response{Status: test.status}
		err := strictDASLRejectNon2xx(&harness.T{}, response, "reference")
		if (err == nil) != test.want {
			t.Errorf("non-2xx status %d error = %v, want acceptance %v", test.status, err, test.want)
		}
		if err != nil {
			var assertion *strictDASLRejectAssertionError
			if !errors.As(err, &assertion) {
				t.Errorf("status %d error has type %T, want assertion", test.status, err)
			}
		}
	}
	for _, test := range []struct {
		status int
		want   int
		ok     bool
	}{{status: 422, want: 422, ok: true}, {status: 400, want: 422, ok: false}, {status: 207, want: 422, ok: false}} {
		err := strictDASLRejectExactStatus(&harness.T{}, &client.Response{Status: test.status}, test.want, "reference")
		if (err == nil) != test.ok {
			t.Errorf("exact status %d/%d error = %v", test.status, test.want, err)
		}
	}
}

func TestStrictDASLRejectReferencePrecondition(t *testing.T) {
	valid := `<D:error xmlns:D="DAV:"><D:search-scope-valid/></D:error>`
	for _, status := range []int{400, 403, 409, 422} {
		if err := strictDASLRejectPrecondition(&harness.T{}, &client.Response{Status: status, Body: []byte(valid)}, "reference"); err != nil {
			t.Errorf("valid precondition status %d: %v", status, err)
		}
	}
	nestedDetail := `<D:error xmlns:D="DAV:"><D:search-scope-valid><D:response><D:href>/dav/missing</D:href><D:status>HTTP/1.1 404 Not Found</D:status></D:response></D:search-scope-valid></D:error>`
	if err := strictDASLRejectPrecondition(&harness.T{}, &client.Response{Status: 403, Body: []byte(nestedDetail)}, "reference"); err != nil {
		t.Errorf("RFC-permitted nested detail was rejected: %v", err)
	}
	for _, test := range []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{name: "success", status: 207, body: valid, want: "appropriate 4xx"},
		{name: "server", status: 500, body: valid, want: "appropriate 4xx"},
		{name: "empty", status: 403, body: "", want: "malformed error XML"},
		{name: "malformed", status: 403, body: `<D:error`, want: "malformed error XML"},
		{name: "wrong-root", status: 403, body: `<D:multistatus xmlns:D="DAV:"/>`, want: "without top-level DAV:error"},
		{name: "missing", status: 403, body: `<D:error xmlns:D="DAV:"/>`, want: "0 direct"},
		{name: "wrong", status: 403, body: `<D:error xmlns:D="DAV:"><D:search-grammar-supported/></D:error>`, want: "0 direct"},
		{name: "nested", status: 403, body: `<D:error xmlns:D="DAV:"><D:wrapper><D:search-scope-valid/></D:wrapper></D:error>`, want: "0 direct"},
		{name: "duplicate", status: 403, body: `<D:error xmlns:D="DAV:"><D:search-scope-valid/><D:search-scope-valid/></D:error>`, want: "2 direct"},
		{name: "result", status: 403, body: `<D:error xmlns:D="DAV:"><D:search-scope-valid/><D:response><D:href>/dav/result</D:href></D:response></D:error>`, want: "outside its precondition"},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := strictDASLRejectPrecondition(&harness.T{}, &client.Response{Status: test.status, Body: []byte(test.body)}, "reference")
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %v, want substring %q", err, test.want)
			}
			var assertion *strictDASLRejectAssertionError
			if !errors.As(err, &assertion) {
				t.Fatalf("error has type %T, want assertion", err)
			}
		})
	}
}

func TestStrictDASLRejectReferenceResponseParser(t *testing.T) {
	probe := strictDASLRejectReferenceProbe()
	baselines := strictDASLRejectReferenceBaselines(t)
	cl := strictDASLRejectReferenceClient(t)
	one := strictDASLRejectReferenceMember("/dav/root/one.txt", "1", 200)
	three := strictDASLRejectReferenceMember("/dav/root/three.txt", "3", 200)
	result, err := strictDASLRejectParseResponse(cl, strictDASLRejectReferenceResponse(probe, strictDASLRejectReferenceMultistatus(one, three)), probe, baselines)
	if err != nil || len(result.responses) != 2 || result.truncated {
		t.Fatalf("valid response = %+v, %v", result, err)
	}
	if err := strictDASLRejectRequirement(result, strictDASLRejectSet("/dav/root/one.txt", "/dav/root/three.txt")); err != nil {
		t.Fatal(err)
	}
	truncated := `<D:response><D:href>/dav/root/</D:href><D:status>HTTP/1.1 507 Insufficient Storage</D:status></D:response>`
	result, err = strictDASLRejectParseResponse(cl, strictDASLRejectReferenceResponse(probe, strictDASLRejectReferenceMultistatus(truncated, one)), probe, baselines)
	if err != nil || !result.truncated || len(result.order) != 1 {
		t.Fatalf("truncated response = %+v, %v", result, err)
	}
	for _, test := range []struct {
		name string
		body string
		want string
	}{
		{name: "malformed", body: `<D:multistatus`, want: "XML"},
		{name: "wrong-root", body: `<D:error xmlns:D="DAV:"/>`, want: "DAV:multistatus"},
		{name: "missing-href", body: strictDASLRejectReferenceMultistatus(`<D:response/>`), want: "one nonempty href"},
		{name: "duplicate", body: strictDASLRejectReferenceMultistatus(one, one), want: "duplicate href"},
		{name: "missing-propstat", body: strictDASLRejectReferenceMultistatus(`<D:response><D:href>/dav/root/one.txt</D:href></D:response>`), want: "omitted DAV:propstat"},
		{name: "out-of-scope", body: strictDASLRejectReferenceMultistatus(strictDASLRejectReferenceMember("/dav/other.txt", "1", 200)), want: "out-of-scope"},
		{name: "wrong-value", body: strictDASLRejectReferenceMultistatus(strictDASLRejectReferenceMember("/dav/root/one.txt", "9", 200)), want: "differs from baseline"},
		{name: "wrong-status", body: strictDASLRejectReferenceMultistatus(strictDASLRejectReferenceMember("/dav/root/one.txt", "1", 500)), want: "status 500 differs from baseline 200"},
		{name: "member-status", body: strictDASLRejectReferenceMultistatus(`<D:response><D:href>/dav/root/one.txt</D:href><D:status>HTTP/1.1 200 OK</D:status></D:response>`), want: "unexpected response-level status"},
		{name: "non-root-507", body: strictDASLRejectReferenceMultistatus(`<D:response><D:href>/dav/root/one.txt</D:href><D:status>HTTP/1.1 507 Insufficient Storage</D:status></D:response>`), want: "unexpected response-level status"},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := strictDASLRejectParseResponse(cl, strictDASLRejectReferenceResponse(probe, test.body), probe, baselines)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %v, want substring %q", err, test.want)
			}
			var assertion *strictDASLRejectAssertionError
			if !errors.As(err, &assertion) {
				t.Fatalf("error has type %T, want assertion", err)
			}
		})
	}
	crossOrigin := strictDASLRejectReferenceMultistatus(strictDASLRejectReferenceMember("http://other.invalid/dav/root/one.txt", "1", 200))
	_, err = strictDASLRejectParseResponse(cl, strictDASLRejectReferenceResponse(probe, crossOrigin), probe, baselines)
	if !errors.Is(err, fixtures.ErrUnsupported) {
		t.Fatalf("cross-origin error = %v, want fixtures.ErrUnsupported", err)
	}
	var assertion *strictDASLRejectAssertionError
	if errors.As(err, &assertion) {
		t.Fatalf("cross-origin reduction was wrapped as an assertion: %v", err)
	}
}

func TestStrictDASLRejectReferenceMatrices(t *testing.T) {
	wantLimits := []string{"", "-1", "1.5", "abc", "1e2", "0x1"}
	if actual := strictDASLRejectInvalidLimits(); !reflect.DeepEqual(actual, wantLimits) {
		t.Fatalf("invalid limits = %q, want %q", actual, wantLimits)
	}
	invalid := map[string]bool{}
	for _, value := range wantLimits {
		invalid[value] = true
	}
	for _, value := range []string{"0", "00", "1", "0002", "999999999999999999999999999999999999"} {
		if invalid[value] {
			t.Errorf("valid unsigned integer %q was included in the invalid matrix", value)
		}
	}
	wantTypes := []strictDASLRejectDatatype{{space: strictDASLXMLSchema, local: "unknown"}, {space: strictDASLRejectNamespace, local: "unknown"}}
	if actual := strictDASLRejectUnknownTypes(); !reflect.DeepEqual(actual, wantTypes) {
		t.Fatalf("unknown types = %+v, want %+v", actual, wantTypes)
	}
	for index, datatype := range wantTypes {
		node, err := strictParseXML([]byte(strictDASLRejectTypedOperand(datatype.space, datatype.local, "1")))
		if err != nil {
			t.Fatal(err)
		}
		wantPrefix := "ns"
		if index == 0 {
			wantPrefix = "xs"
		}
		if actual := strictXMLAttr(node, strictDASLXMLSchemaInstance, "type"); actual != wantPrefix+":unknown" {
			t.Errorf("typed operand %d xsi:type = %q", index, actual)
		}
	}
	run := &strictDASLRejectRun{root: "/dav/root/", one: "/dav/root/one.txt", three: "/dav/root/three.txt"}
	probes := run.operatorProbes()
	wantOperators := []struct{ space, local string }{{davNamespace, "like"}, {davNamespace, "contains"}, {davNamespace, "language-defined"}, {davNamespace, "language-matches"}, {strictDASLRejectNamespace, "unsupported"}}
	if len(probes) != len(wantOperators) {
		t.Fatalf("got %d operator probes, want %d", len(probes), len(wantOperators))
	}
	for index, want := range wantOperators {
		probe := probes[index]
		if probe.space != want.space || probe.local != want.local {
			t.Errorf("operator %d = %s %s, want %s %s", index, probe.space, probe.local, want.space, want.local)
		}
		root, err := strictParseXML(strictDASLRejectBody(probe.probe))
		if err != nil {
			t.Fatal(err)
		}
		if strictDASLRejectReferenceDescendant(root, want.space, want.local) == nil {
			t.Errorf("operator body %d omitted %s %s", index, want.space, want.local)
		}
	}
	schema := strictDASLSchema{operators: []strictDASLOperator{{name: strictPrincipalSearchProperty{space: davNamespace, local: "like"}}}}
	if !strictDASLRejectOperatorAdvertised(schema, davNamespace, "like") {
		t.Error("expanded-name advertised operator was not found")
	}
	if strictDASLRejectOperatorAdvertised(schema, strictDASLRejectNamespace, "like") {
		t.Error("different-namespace operator was treated as advertised")
	}
}

func strictDASLRejectReferenceSnapshot(t *testing.T) strictDASLRejectSnapshot {
	t.Helper()
	property := strictDASLRejectProperty("getcontentlength")
	return strictDASLRejectSnapshot{
		members: map[string][]string{"/dav/": {"/dav/a.txt"}},
		bodies:  map[string]string{"/dav/a.txt": "a"},
		values:  map[string]strictDASLValue{strictDASLRejectSnapshotKey("/dav/a.txt", property): strictDASLRejectReferenceValue(t, "getcontentlength", "1")},
	}
}

func TestStrictDASLRejectReferenceSnapshots(t *testing.T) {
	left := strictDASLRejectReferenceSnapshot(t)
	equivalent := strictDASLRejectReferenceSnapshot(t)
	property := strictDASLRejectProperty("getcontentlength")
	node, err := strictParseXML([]byte(`<X:getcontentlength xmlns:X="DAV:">1</X:getcontentlength>`))
	if err != nil {
		t.Fatal(err)
	}
	equivalent.values[strictDASLRejectSnapshotKey("/dav/a.txt", property)] = strictDASLValue{status: 200, node: node}
	if !strictDASLRejectSnapshotsEqual(left, equivalent) {
		t.Fatal("semantically equivalent property XML was treated as changed")
	}
	for _, test := range []struct {
		name   string
		mutate func(*strictDASLRejectSnapshot)
	}{
		{name: "members", mutate: func(snapshot *strictDASLRejectSnapshot) { snapshot.members["/dav/"] = []string{"/dav/other.txt"} }},
		{name: "body", mutate: func(snapshot *strictDASLRejectSnapshot) { snapshot.bodies["/dav/a.txt"] = "changed" }},
		{name: "status", mutate: func(snapshot *strictDASLRejectSnapshot) {
			key := strictDASLRejectSnapshotKey("/dav/a.txt", property)
			value := snapshot.values[key]
			value.status = 404
			snapshot.values[key] = value
		}},
		{name: "value", mutate: func(snapshot *strictDASLRejectSnapshot) {
			snapshot.values[strictDASLRejectSnapshotKey("/dav/a.txt", property)] = strictDASLRejectReferenceValue(t, "getcontentlength", "2")
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			right := strictDASLRejectReferenceSnapshot(t)
			test.mutate(&right)
			if strictDASLRejectSnapshotsEqual(left, right) {
				t.Fatal("changed snapshot compared equal")
			}
		})
	}
}

func TestStrictDASLRejectRegistrationReference(t *testing.T) {
	runner := harness.New(harness.Options{})
	Register(runner)
	found := 0
	for _, group := range runner.Groups() {
		for _, registered := range group.Cases {
			if registered.ID != strictDASLRejectCaseID {
				continue
			}
			found++
			if group.Name != "strict-dasl" || registered.Group != "strict-dasl" || registered.Kind != harness.Negative || registered.Run == nil {
				t.Fatalf("unexpected registration group = %s case = %+v", group.Name, registered)
			}
			features := strictDASLRejectFeatures()
			if !registered.RequiresFunc(features) || !features.Requires(registered.Requires...) {
				t.Fatal("complete DASL features did not satisfy the registration gate")
			}
			withoutToken := strictDASLRejectFeatures()
			withoutToken.DAVTokens = map[string]bool{}
			if withoutToken.Requires(registered.Requires...) {
				t.Fatal("registration gate accepted a missing basicsearch token")
			}
			withoutDASL := strictDASLRejectFeatures()
			withoutDASL.HasDASL = false
			if registered.RequiresFunc(withoutDASL) {
				t.Fatal("registration gate accepted HasDASL=false")
			}
		}
	}
	if found != 1 {
		t.Fatalf("registered %d 19f.8b cases, want exactly one", found)
	}
}
