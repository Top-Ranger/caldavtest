package groups

import (
	"context"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

func TestStrictBindFailureReferenceMatrix(t *testing.T) {
	expected := []strictBindFailureProfile{
		{name: "bind-malformed-xml", method: "BIND", bodyKind: strictBindFailureBodyMalformed},
		{name: "bind-wrong-root", method: "BIND", bodyKind: strictBindFailureBodyWrongRoot},
		{name: "bind-missing-segment-element", method: "BIND", bodyKind: strictBindFailureBodyMissingSegment},
		{name: "bind-missing-href-element", method: "BIND", bodyKind: strictBindFailureBodyMissingHref},
		{name: "bind-into-collection", method: "BIND", precondition: "bind-into-collection", targetKind: strictBindFailureTargetFile},
		{name: "bind-source-exists", method: "BIND", precondition: "bind-source-exists", hrefKind: strictBindFailureHrefMissing},
		{name: "bind-binding-allowed", method: "BIND", precondition: "binding-allowed", adaptive: true},
		{name: "bind-cross-server", method: "BIND", precondition: "cross-server-binding", hrefKind: strictBindFailureHrefCrossServer, adaptive: true},
		{name: "bind-name-empty", method: "BIND", precondition: "name-allowed", segment: "", segmentSet: true},
		{name: "bind-name-slash", method: "BIND", precondition: "name-allowed", segment: "a/b", segmentSet: true},
		{name: "bind-can-overwrite", method: "BIND", precondition: "can-overwrite", expectedStatus: http.StatusPreconditionFailed, overwrite: "F", controlOverwrite: true, existing: true},
		{name: "bind-cycle", method: "BIND", precondition: "cycle-allowed", hrefKind: strictBindFailureHrefCycle, adaptive: true, cycle: true},
		{name: "bind-locked-update", method: "BIND", precondition: "locked-update-allowed", lockKind: strictBindFailureLockDestinationCollection},
		{name: "bind-locked-overwrite", method: "BIND", precondition: "locked-overwrite-allowed", lockKind: strictBindFailureLockDestinationBinding, controlOverwrite: true, existing: true},
		{name: "unbind-malformed-xml", method: "UNBIND", bodyKind: strictBindFailureBodyMalformed},
		{name: "unbind-wrong-root", method: "UNBIND", bodyKind: strictBindFailureBodyWrongRoot},
		{name: "unbind-missing-segment-element", method: "UNBIND", bodyKind: strictBindFailureBodyMissingSegment},
		{name: "unbind-from-collection", method: "UNBIND", precondition: "unbind-from-collection", targetKind: strictBindFailureTargetFile},
		{name: "unbind-source-exists", method: "UNBIND", precondition: "unbind-source-exists", segment: "missing.txt", segmentSet: true},
		{name: "unbind-locked-update", method: "UNBIND", precondition: "locked-update-allowed", lockKind: strictBindFailureLockDestinationCollection},
		{name: "unbind-protected-deletion", method: "UNBIND", precondition: "protected-url-deletion-allowed", lockKind: strictBindFailureLockDestinationBinding},
		{name: "rebind-malformed-xml", method: "REBIND", bodyKind: strictBindFailureBodyMalformed},
		{name: "rebind-wrong-root", method: "REBIND", bodyKind: strictBindFailureBodyWrongRoot},
		{name: "rebind-missing-segment-element", method: "REBIND", bodyKind: strictBindFailureBodyMissingSegment},
		{name: "rebind-missing-href-element", method: "REBIND", bodyKind: strictBindFailureBodyMissingHref},
		{name: "rebind-into-collection", method: "REBIND", precondition: "rebind-into-collection", targetKind: strictBindFailureTargetFile},
		{name: "rebind-source-exists", method: "REBIND", precondition: "rebind-source-exists", hrefKind: strictBindFailureHrefMissing},
		{name: "rebind-cross-server", method: "REBIND", precondition: "cross-server-binding", hrefKind: strictBindFailureHrefCrossServer, adaptive: true},
		{name: "rebind-name-empty", method: "REBIND", precondition: "name-allowed", segment: "", segmentSet: true},
		{name: "rebind-name-slash", method: "REBIND", precondition: "name-allowed", segment: "a/b", segmentSet: true},
		{name: "rebind-can-overwrite", method: "REBIND", precondition: "can-overwrite", expectedStatus: http.StatusPreconditionFailed, overwrite: "F", controlOverwrite: true, existing: true},
		{name: "rebind-cycle", method: "REBIND", precondition: "cycle-allowed", hrefKind: strictBindFailureHrefCycleAlias, adaptive: true, cycle: true},
		{name: "rebind-locked-update", method: "REBIND", precondition: "locked-update-allowed", lockKind: strictBindFailureLockDestinationCollection},
		{name: "rebind-protected-modification", method: "REBIND", precondition: "protected-url-modification-allowed", lockKind: strictBindFailureLockDestinationBinding, controlOverwrite: true, existing: true},
		{name: "rebind-locked-source-collection", method: "REBIND", precondition: "locked-source-collection-update-allowed", lockKind: strictBindFailureLockSourceCollection},
		{name: "rebind-protected-source-deletion", method: "REBIND", precondition: "protected-source-url-deletion-allowed", lockKind: strictBindFailureLockSourceBinding},
	}
	profiles := strictBindFailureProfiles()
	if !reflect.DeepEqual(profiles, expected) {
		t.Fatalf("profiles differ from literal reference\n got: %+v\nwant: %+v", profiles, expected)
	}
	unique := map[string]bool{}
	qualified := map[string]bool{}
	uniqueByMethod := map[string]map[string]bool{"BIND": {}, "UNBIND": {}, "REBIND": {}}
	namedByMethod := map[string]int{}
	malformed := 0
	for _, profile := range profiles {
		if profile.precondition == "" {
			malformed++
			continue
		}
		unique[profile.precondition] = true
		qualified[profile.method+"/"+profile.precondition] = true
		uniqueByMethod[profile.method][profile.precondition] = true
		namedByMethod[profile.method]++
		if profile.expectedStatus != 0 && profile.precondition != "can-overwrite" {
			t.Errorf("%s has unexpected fixed status %d", profile.name, profile.expectedStatus)
		}
		if profile.precondition == "can-overwrite" && (profile.expectedStatus != http.StatusPreconditionFailed || profile.overwrite != "F") {
			t.Errorf("%s does not pin Overwrite F to 412", profile.name)
		}
	}
	if len(profiles) != 36 || malformed != 11 || len(unique) != 17 || len(qualified) != 23 {
		t.Errorf("profiles/malformed/global/qualified = %d/%d/%d/%d, want 36/11/17/23", len(profiles), malformed, len(unique), len(qualified))
	}
	for method, wantUnique := range map[string]int{"BIND": 9, "UNBIND": 4, "REBIND": 10} {
		if len(uniqueByMethod[method]) != wantUnique {
			t.Errorf("%s unique preconditions = %d, want %d", method, len(uniqueByMethod[method]), wantUnique)
		}
	}
	if !reflect.DeepEqual(namedByMethod, map[string]int{"BIND": 10, "UNBIND": 4, "REBIND": 11}) {
		t.Errorf("named profiles by method = %v", namedByMethod)
	}
}

func TestStrictBindFailureReferenceBodies(t *testing.T) {
	valid := strictBindFailureBody("BIND", strictBindFailureBodyValid, "a&b", "/dav/a&b")
	root, err := strictParseXML(valid)
	if err != nil || root.Name.Local != "bind" || strictXMLText(strictXMLFirst(root, davNamespace, "segment")) != "a&b" || strictXMLText(strictXMLFirst(root, davNamespace, "href")) != "/dav/a&b" {
		t.Errorf("valid BIND body = %s, root=%+v err=%v", valid, root, err)
	}
	unbind := strictBindFailureBody("UNBIND", strictBindFailureBodyValid, "alias.txt", "ignored")
	root, err = strictParseXML(unbind)
	if err != nil || root.Name.Local != "unbind" || strictXMLFirst(root, davNamespace, "href") != nil {
		t.Errorf("valid UNBIND body = %s, root=%+v err=%v", unbind, root, err)
	}
	for _, kind := range []strictBindFailureBodyKind{strictBindFailureBodyMalformed, strictBindFailureBodyWrongRoot, strictBindFailureBodyMissingSegment, strictBindFailureBodyMissingHref} {
		body := strictBindFailureBody("REBIND", kind, "alias.txt", "/dav/source")
		root, err = strictParseXML(body)
		switch kind {
		case strictBindFailureBodyMalformed:
			if err == nil {
				t.Errorf("malformed body parsed: %s", body)
			}
		case strictBindFailureBodyWrongRoot:
			if err != nil || root.Name.Local != "wrong" {
				t.Errorf("wrong-root body = %s, root=%+v err=%v", body, root, err)
			}
		case strictBindFailureBodyMissingSegment:
			if err != nil || strictXMLFirst(root, davNamespace, "segment") != nil {
				t.Errorf("missing-segment body = %s", body)
			}
		case strictBindFailureBodyMissingHref:
			if err != nil || strictXMLFirst(root, davNamespace, "href") != nil {
				t.Errorf("missing-href body = %s", body)
			}
		}
	}
}

func TestStrictBindFailureReferenceErrors(t *testing.T) {
	for _, test := range []struct {
		name         string
		status       int
		body         string
		precondition string
		expected     int
		conditional  bool
		want         bool
	}{
		{name: "actual refusal", status: 403, body: `<D:error xmlns:D="DAV:"><D:binding-allowed/></D:error>`, precondition: "binding-allowed", want: true},
		{name: "empty malformed refusal", status: 400, want: true},
		{name: "missing named error", status: 403, precondition: "binding-allowed", want: false},
		{name: "nested precondition", status: 409, body: `<D:error xmlns:D="DAV:"><D:wrapper><D:bind-source-exists/></D:wrapper></D:error>`, precondition: "bind-source-exists", want: false},
		{name: "wrong root", status: 409, body: `<D:wrong xmlns:D="DAV:"><D:bind-source-exists/></D:wrong>`, precondition: "bind-source-exists", want: false},
		{name: "unconditional 412", status: 412, body: `<D:error xmlns:D="DAV:"><D:bind-source-exists/></D:error>`, precondition: "bind-source-exists", want: false},
		{name: "conditional overwrite", status: 412, body: `<D:error xmlns:D="DAV:"><D:can-overwrite/></D:error>`, precondition: "can-overwrite", expected: 412, conditional: true, want: true},
		{name: "conditional wrong status", status: 403, body: `<D:error xmlns:D="DAV:"><D:can-overwrite/></D:error>`, precondition: "can-overwrite", expected: 412, conditional: true, want: false},
		{name: "success is not refusal", status: 201, want: false},
	} {
		t.Run(test.name, func(t *testing.T) {
			response := &client.Response{Status: test.status, Body: []byte(test.body), Headers: http.Header{}}
			if got := strictBindFailureResponseError(&harness.T{}, "reference", response, test.precondition, test.expected, test.conditional); got != test.want {
				t.Errorf("valid = %t, want %t", got, test.want)
			}
		})
	}
}

func strictBindFailureReferenceMapped() strictBindFailurePathState {
	return strictBindFailurePathState{
		strictHeaderPathState: strictHeaderPathState{
			GETStatus: http.StatusOK, Body: "content", ETag: "etag", PropfindStatus: http.StatusMultiStatus,
			ResourceType: strictLivePropertyValue{Status: http.StatusOK}, Marker: strictLivePropertyValue{Status: http.StatusOK, Text: "marker"},
			MembersStatus: http.StatusMultiStatus, Members: []string{"/dav/source"},
		},
		ResourceID: "urn:uuid:00000000-0000-0000-0000-000000000001", ResourceIDStatus: http.StatusOK,
		LockTokens: []string{"urn:uuid:lock"},
	}
}

func strictBindFailureReferenceAbsent() strictBindFailurePathState {
	return strictBindFailurePathState{strictHeaderPathState: strictHeaderPathState{GETStatus: http.StatusNotFound, PropfindStatus: http.StatusNotFound}, ResourceIDStatus: http.StatusNotFound}
}

func TestStrictBindFailureReferenceSuccessResponses(t *testing.T) {
	for _, test := range []struct {
		name      string
		method    string
		status    int
		statuses  []int
		body      string
		wantError bool
	}{
		{name: "BIND new", method: "BIND", status: 201, statuses: []int{201}, body: `<D:bind-response xmlns:D="DAV:"/>`},
		{name: "BIND replacement 200", method: "BIND", status: 200, statuses: []int{200, 204}, body: `<D:bind-response xmlns:D="DAV:"/>`},
		{name: "BIND replacement 204", method: "BIND", status: 204, statuses: []int{200, 204}},
		{name: "UNBIND 200", method: "UNBIND", status: 200, statuses: []int{200, 204}, body: `<D:unbind-response xmlns:D="DAV:"/>`},
		{name: "UNBIND 204", method: "UNBIND", status: 204, statuses: []int{200, 204}},
		{name: "REBIND new", method: "REBIND", status: 201, statuses: []int{201}, body: `<D:rebind-response xmlns:D="DAV:"/>`},
		{name: "REBIND replacement 200", method: "REBIND", status: 200, statuses: []int{200, 204}, body: `<D:rebind-response xmlns:D="DAV:"/>`},
		{name: "REBIND replacement 204", method: "REBIND", status: 204, statuses: []int{200, 204}},
		{name: "wrong response root", method: "BIND", status: 201, statuses: []int{201}, body: `<D:unbind-response xmlns:D="DAV:"/>`, wantError: true},
		{name: "wrong status", method: "BIND", status: 200, statuses: []int{201}, wantError: true},
		{name: "malformed response", method: "REBIND", status: 201, statuses: []int{201}, body: `<`, wantError: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			harnessT := &harness.T{}
			state := &strictBindFailureState{base: &strictHeaderRunState{t: harnessT}}
			fixture := &strictBindFailureFixture{state: state, name: "reference", header: strictHeaderFixture{existing: map[string]bool{}, bodyPaths: map[string]bool{}, destinationOf: map[string]string{}}, names: map[string]string{}, locks: map[string]map[string]bool{}}
			mapped := strictBindFailureReferenceMapped()
			absent := strictBindFailureReferenceAbsent()
			before := strictBindFailureSnapshot{Paths: map[string]strictBindFailurePathState{"/dav": {}, "/dav/source": mapped, "/dav/destination": absent}}
			after := strictBindFailureSnapshot{Paths: map[string]strictBindFailurePathState{"/dav": {}, "/dav/source": mapped, "/dav/destination": mapped}}
			invocation := strictBindFailureInvocation{method: test.method, sourcePath: "/dav/source", destPath: "/dav/destination", successStatuses: test.statuses}
			if test.method == "UNBIND" {
				before.Paths["/dav/destination"] = mapped
				after.Paths["/dav/destination"] = absent
			}
			if test.method == "REBIND" {
				after.Paths["/dav/source"] = absent
			}
			response := &client.Response{Status: test.status, Body: []byte(test.body), Headers: http.Header{}}
			err := strictBindFailureValidateSuccess(context.Background(), fixture, invocation, response, before, after)
			if (err != nil) != test.wantError {
				t.Errorf("error = %v, wantError %t", err, test.wantError)
			}
		})
	}
}

func TestStrictBindFailureReferenceRollbackDiff(t *testing.T) {
	path := "/dav/resource"
	before := strictBindFailureSnapshot{Paths: map[string]strictBindFailurePathState{path: strictBindFailureReferenceMapped()}}
	if differences := strictBindFailureDiff(before, before); len(differences) != 0 {
		t.Fatalf("unchanged snapshot diff = %v", differences)
	}
	for _, test := range []struct {
		name   string
		mutate func(*strictBindFailurePathState)
	}{
		{name: "GET status", mutate: func(state *strictBindFailurePathState) { state.GETStatus = 500 }},
		{name: "content", mutate: func(state *strictBindFailurePathState) { state.Body = "changed" }},
		{name: "ETag", mutate: func(state *strictBindFailurePathState) { state.ETag = "changed" }},
		{name: "PROPFIND status", mutate: func(state *strictBindFailurePathState) { state.PropfindStatus = 500 }},
		{name: "resource type", mutate: func(state *strictBindFailurePathState) { state.ResourceType.Collection = true }},
		{name: "dead marker", mutate: func(state *strictBindFailurePathState) { state.Marker.Text = "changed" }},
		{name: "membership status", mutate: func(state *strictBindFailurePathState) { state.MembersStatus = 500 }},
		{name: "membership", mutate: func(state *strictBindFailurePathState) { state.Members = []string{"/dav/other"} }},
		{name: "resource id status", mutate: func(state *strictBindFailurePathState) { state.ResourceIDStatus = 404 }},
		{name: "resource id", mutate: func(state *strictBindFailurePathState) { state.ResourceID = "urn:uuid:changed" }},
		{name: "lock tokens", mutate: func(state *strictBindFailurePathState) { state.LockTokens = []string{"urn:uuid:changed"} }},
	} {
		t.Run(test.name, func(t *testing.T) {
			after := strictBindFailureSnapshot{Paths: map[string]strictBindFailurePathState{path: strictBindFailureReferenceMapped()}}
			state := after.Paths[path]
			test.mutate(&state)
			after.Paths[path] = state
			if differences := strictBindFailureDiff(before, after); !reflect.DeepEqual(differences, []string{path}) {
				t.Errorf("diff = %v, want %q", differences, path)
			}
		})
	}
}

func TestStrictBindFailureReferenceLoopShapes(t *testing.T) {
	identifier := "urn:uuid:00000000-0000-0000-0000-000000000001"
	valid := []strictBindFailureLoopResponse{
		{href: "/dav/a", path: "/dav/a", id: identifier, statuses: []strictBindFailureLoopStatus{{code: 200, id: identifier, propstat: true}}},
		{href: "/dav/a/cycle", path: "/dav/a/cycle", statuses: []strictBindFailureLoopStatus{{code: 208, id: identifier, propstat: true}}},
	}
	if !strictBindFailureCheck208(&harness.T{}, valid) {
		t.Errorf("valid 208 shape rejected")
	}
	for _, test := range []struct {
		name      string
		responses []strictBindFailureLoopResponse
		want      bool
	}{
		{name: "unreported id", responses: []strictBindFailureLoopResponse{valid[1], valid[0]}, want: false},
		{name: "missing id", responses: []strictBindFailureLoopResponse{valid[0], {href: "/dav/a/cycle", path: "/dav/a/cycle", statuses: []strictBindFailureLoopStatus{{code: 208, propstat: true}}}}, want: false},
		{name: "direct status 208", responses: []strictBindFailureLoopResponse{valid[0], {href: "/dav/a/cycle", path: "/dav/a/cycle", statuses: []strictBindFailureLoopStatus{{code: 208, id: identifier}}}}, want: false},
		{name: "descendant", responses: []strictBindFailureLoopResponse{valid[0], valid[1], {href: "/dav/a/cycle/child", path: "/dav/a/cycle/child"}}, want: false},
		{name: "similar sibling", responses: []strictBindFailureLoopResponse{valid[0], valid[1], {href: "/dav/a/cycle-other", path: "/dav/a/cycle-other"}}, want: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := strictBindFailureCheck208(&harness.T{}, test.responses); got != test.want {
				t.Errorf("valid = %t, want %t", got, test.want)
			}
		})
	}
}

func TestStrictBindFailureReferenceLoopHrefs(t *testing.T) {
	cl, err := client.New(config.ClientConfig{Server: "http://example.test"})
	if err != nil {
		t.Fatal(err)
	}
	harnessT := &harness.T{Client: cl}
	for _, test := range []struct {
		name       string
		href       string
		path       string
		sameOrigin bool
		valid      bool
	}{
		{name: "relative", href: "/dav/a", path: "/dav/a", sameOrigin: true, valid: true},
		{name: "default port", href: "http://example.test:80/dav/a", path: "/dav/a", sameOrigin: true, valid: true},
		{name: "cross origin", href: "http://127.0.0.1:1/dav/a", sameOrigin: false, valid: true},
		{name: "cross origin credentials", href: "http://user:secret@127.0.0.1:1/dav/a", sameOrigin: false, valid: true},
		{name: "same origin query", href: "http://example.test/dav/a?token=secret", sameOrigin: true, valid: false},
		{name: "malformed", href: "://secret", sameOrigin: true, valid: false},
	} {
		t.Run(test.name, func(t *testing.T) {
			path, sameOrigin, valid := strictBindFailureLoopHref(harnessT, test.href)
			if path != test.path || sameOrigin != test.sameOrigin || valid != test.valid {
				t.Errorf("path/sameOrigin/valid = %q/%t/%t, want %q/%t/%t", path, sameOrigin, valid, test.path, test.sameOrigin, test.valid)
			}
		})
	}
	body := []byte(`<D:multistatus xmlns:D="DAV:"><D:response><D:href>/dav/a</D:href><D:propstat><D:prop><D:resource-id><D:href>relative-id</D:href></D:resource-id></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`)
	if _, valid, _ := strictBindFailureParseLoop(harnessT, body); valid {
		t.Errorf("relative resource-id accepted")
	}
	cross := []byte(`<D:multistatus xmlns:D="DAV:"><D:response><D:href>http://127.0.0.1:1/dav/a</D:href><D:status>HTTP/1.1 508 Loop Detected</D:status></D:response></D:multistatus>`)
	if _, valid, reduced := strictBindFailureParseLoop(harnessT, cross); !valid || !reduced {
		t.Errorf("cross-origin valid/reduced = %t/%t, want true/true", valid, reduced)
	}
}

func TestStrictBindFailureCandidateWire(t *testing.T) {
	fake := newStrictBindFailureFake("")
	result := runStrictBindFailureFakeCase(t, fake, nil, true)
	if result.Status != harness.StatusPass {
		t.Fatalf("status = %s: %s", result.Status, result.Detail)
	}
	profiles := strictBindFailureProfiles()
	counts := map[string]int{}
	crossServer := 0
	infinity := map[string]int{}
	for _, logged := range fake.requests {
		if logged.method == "PROPFIND" && logged.header.Get("Depth") == "infinity" {
			aware := "non-aware"
			if logged.header.Get("DAV") == "bind" {
				aware = "aware"
			}
			infinity[aware]++
			if !strings.HasSuffix(logged.path, "/cycle") {
				t.Errorf("infinity path = %q", logged.path)
			}
		}
		if logged.method != "BIND" && logged.method != "UNBIND" && logged.method != "REBIND" {
			continue
		}
		segment, href, _, valid := strictBindFailureFakeDecode([]byte(logged.body), logged.method)
		if !valid || !strictBindFailureFakeCandidate(&http.Request{Method: logged.method}, logged.path, segment) {
			continue
		}
		counts[logged.method]++
		var profile *strictBindFailureProfile
		for index := range profiles {
			if strings.Contains(logged.path, "/"+profiles[index].name+"/") {
				profile = &profiles[index]
				break
			}
		}
		if profile == nil {
			t.Errorf("candidate has no profile: %s %s", logged.method, logged.path)
			continue
		}
		if logged.header.Get("DAV") != "bind" || !strings.Contains(logged.header.Get("Content-Type"), "application/xml") {
			t.Errorf("%s DAV/Content-Type = %q/%q", profile.name, logged.header.Get("DAV"), logged.header.Get("Content-Type"))
		}
		if logged.header.Get("If") != "" {
			t.Errorf("%s candidate unexpectedly supplied If", profile.name)
		}
		if logged.header.Get("Overwrite") != profile.overwrite {
			t.Errorf("%s Overwrite = %q, want %q", profile.name, logged.header.Get("Overwrite"), profile.overwrite)
		}
		if profile.hrefKind == strictBindFailureHrefCrossServer {
			crossServer++
			parsed, err := url.Parse(href)
			if err != nil || parsed.Scheme != "http" || parsed.Host != "127.0.0.1:1" {
				t.Errorf("%s cross-server href = %q", profile.name, href)
			}
		}
	}
	if !reflect.DeepEqual(counts, map[string]int{"BIND": 10, "UNBIND": 4, "REBIND": 11}) {
		t.Errorf("valid candidate counts = %v", counts)
	}
	if crossServer != 2 || !reflect.DeepEqual(infinity, map[string]int{"aware": 2, "non-aware": 2}) {
		t.Errorf("cross-server/infinity = %d/%v", crossServer, infinity)
	}
}

func TestStrictBindFailureExactlyOneNegativeRegistration(t *testing.T) {
	runner := harness.New(harness.Options{})
	Register(runner)
	matches := 0
	for _, group := range runner.Groups() {
		for _, registered := range group.Cases {
			if registered.ID != strictBindFailureCaseID {
				continue
			}
			matches++
			if registered.Kind != harness.Negative || registered.Group != "strict-bind-failure" || !reflect.DeepEqual(registered.Requires, []string{"bind"}) {
				t.Errorf("registration = kind %v group %q requires %v", registered.Kind, registered.Group, registered.Requires)
			}
			features := &discovery.Features{}
			if registered.RequiresFunc == nil {
				t.Errorf("registration gate is nil")
			} else {
				if registered.RequiresFunc(features) {
					t.Errorf("registration gate accepted missing BIND")
				}
				features.HasBind = true
				if !registered.RequiresFunc(features) {
					t.Errorf("registration gate rejected BIND")
				}
			}
		}
	}
	if matches != 1 {
		t.Errorf("registered matches = %d, want exactly one", matches)
	}
}
