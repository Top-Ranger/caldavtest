package groups

import (
	"encoding/xml"
	"errors"
	"net/url"
	"strings"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

func strictDASLInvalidReferenceXML(t *testing.T, body string) *strictXMLNode {
	t.Helper()
	root, err := strictParseXML([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func TestStrictDASLInvalidPreconditionReference(t *testing.T) {
	for _, status := range []int{400, 403, 409, 422} {
		response := &client.Response{Status: status, Body: []byte(`<D:error xmlns:D="DAV:"><D:search-scope-valid><D:response><D:href>/dav/missing</D:href><D:status>HTTP/1.1 404 Not Found</D:status></D:response></D:search-scope-valid></D:error>`)}
		if err := strictDASLInvalidPrecondition(&harness.T{}, response, "search-scope-valid", "reference"); err != nil {
			t.Errorf("status %d with nested error detail: %v", status, err)
		}
	}
	for _, test := range []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{name: "success-status", status: 207, body: `<D:error xmlns:D="DAV:"><D:search-scope-valid/></D:error>`, want: "appropriate 4xx"},
		{name: "server-status", status: 500, body: `<D:error xmlns:D="DAV:"><D:search-scope-valid/></D:error>`, want: "appropriate 4xx"},
		{name: "malformed", status: 403, body: `not-xml`, want: "malformed error XML"},
		{name: "result-root", status: 403, body: `<D:multistatus xmlns:D="DAV:"/>`, want: "top-level DAV:error"},
		{name: "wrong-condition", status: 403, body: `<D:error xmlns:D="DAV:"><D:search-grammar-supported/></D:error>`, want: "0 direct DAV:search-scope-valid"},
		{name: "nested-condition", status: 403, body: `<D:error xmlns:D="DAV:"><D:wrapper><D:search-scope-valid/></D:wrapper></D:error>`, want: "0 direct DAV:search-scope-valid"},
		{name: "duplicate-condition", status: 403, body: `<D:error xmlns:D="DAV:"><D:search-scope-valid/><D:search-scope-valid/></D:error>`, want: "2 direct DAV:search-scope-valid"},
		{name: "result-outside-condition", status: 403, body: `<D:error xmlns:D="DAV:"><D:search-scope-valid/><D:response><D:href>/dav/result</D:href></D:response></D:error>`, want: "outside its precondition"},
	} {
		t.Run(test.name, func(t *testing.T) {
			response := &client.Response{Status: test.status, Body: []byte(test.body)}
			err := strictDASLInvalidPrecondition(&harness.T{}, response, "search-scope-valid", "reference")
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %v, want substring %q", err, test.want)
			}
		})
	}
}

func strictDASLInvalidReferenceNode(collection bool) *strictXMLNode {
	node := &strictXMLNode{Name: xml.Name{Space: davNamespace, Local: "resourcetype"}}
	if collection {
		node.Children = []*strictXMLNode{{Name: xml.Name{Space: davNamespace, Local: "collection"}}}
	}
	return node
}

func strictDASLInvalidReferenceResponse(href string, collection bool) string {
	resourcetype := `<D:resourcetype/>`
	if collection {
		resourcetype = `<D:resourcetype><D:collection/></D:resourcetype>`
	}
	return `<D:response><D:href>` + href + `</D:href><D:propstat><D:prop>` + resourcetype + `</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`
}

func strictDASLInvalidReferenceMultistatus(responses ...string) []byte {
	return []byte(`<D:multistatus xmlns:D="DAV:">` + strings.Join(responses, "") + `</D:multistatus>`)
}

func TestStrictDASLInvalidResultReference(t *testing.T) {
	cl, err := client.New(config.ClientConfig{Server: "http://example.com/dav/root-a"})
	if err != nil {
		t.Fatal(err)
	}
	harnessT := &harness.T{Client: cl}
	baseline := map[string]strictDASLScopeBaseline{
		"/dav/root-a": {node: strictDASLInvalidReferenceNode(true), collection: true},
		"/dav/root-b": {node: strictDASLInvalidReferenceNode(true), collection: true},
	}
	responseURL := &url.URL{Scheme: "http", Host: "example.com", Path: "/dav/root-a"}
	response := &client.Response{Status: 207, URL: responseURL, Body: strictDASLInvalidReferenceMultistatus(
		strictDASLInvalidReferenceResponse("/dav/root-a", true),
		strictDASLInvalidReferenceResponse("/dav/root-b", true),
	)}
	result, truncated, err := strictDASLInvalidResult(harnessT, response, "/dav/root-a", baseline)
	if err != nil || truncated || len(result.responses) != 2 {
		t.Fatalf("valid result = %+v truncated %v err %v", result, truncated, err)
	}
	response.Body = strictDASLInvalidReferenceMultistatus(
		strictDASLInvalidReferenceResponse("/dav/root-a", true),
		strictDASLInvalidReferenceResponse("/dav/root-a", true),
	)
	if _, _, err := strictDASLInvalidResult(harnessT, response, "/dav/root-a", baseline); err == nil || !strings.Contains(err.Error(), "duplicate href") {
		t.Errorf("duplicate response error = %v", err)
	}
	response.Body = strictDASLInvalidReferenceMultistatus(`<D:response><D:href>/dav/root-a</D:href></D:response>`)
	if _, _, err := strictDASLInvalidResult(harnessT, response, "/dav/root-a", baseline); err == nil || !strings.Contains(err.Error(), "omitted DAV:propstat") {
		t.Errorf("missing propstat error = %v", err)
	}
	response.Body = strictDASLInvalidReferenceMultistatus(strictDASLInvalidReferenceResponse("/dav/root-a", false))
	if _, _, err := strictDASLInvalidResult(harnessT, response, "/dav/root-a", baseline); err == nil || !strings.Contains(err.Error(), "changed DAV:resourcetype") {
		t.Errorf("wrong resourcetype error = %v", err)
	}
	response.Body = strictDASLInvalidReferenceMultistatus(
		strictDASLInvalidReferenceResponse("/dav/root-a", true),
		`<D:response><D:href>/dav/root-a</D:href><D:status>HTTP/1.1 507 Insufficient Storage</D:status></D:response>`,
	)
	result, truncated, err = strictDASLInvalidResult(harnessT, response, "/dav/root-a", baseline)
	if err != nil || !truncated || len(result.responses) != 1 {
		t.Fatalf("truncated result = %+v truncated %v err %v", result, truncated, err)
	}
	response.Body = strictDASLInvalidReferenceMultistatus(strictDASLInvalidReferenceResponse("http://other.invalid/dav/root-a", true))
	if _, _, err := strictDASLInvalidResult(harnessT, response, "/dav/root-a", baseline); !errors.Is(err, fixtures.ErrUnsupported) {
		t.Errorf("cross-origin error = %v, want ErrUnsupported", err)
	}
}

func TestStrictDASLInvalidGrammarPropertyReference(t *testing.T) {
	basicOnly := strictDASLInvalidReferenceXML(t, `<D:supported-query-grammar-set xmlns:D="DAV:"><D:supported-query-grammar><D:grammar><D:basicsearch/></D:grammar></D:supported-query-grammar></D:supported-query-grammar-set>`)
	advertised, err := strictDASLInvalidGrammarInProperty(basicOnly)
	if err != nil || advertised {
		t.Fatalf("basic-only advertised = %v, err = %v", advertised, err)
	}
	withExtension := strictDASLInvalidReferenceXML(t, `<D:supported-query-grammar-set xmlns:D="DAV:" xmlns:X="`+strictDASLInvalidGrammarSpace+`"><D:supported-query-grammar><D:grammar><D:basicsearch/></D:grammar></D:supported-query-grammar><D:supported-query-grammar><D:grammar><X:unsupported/></D:grammar></D:supported-query-grammar></D:supported-query-grammar-set>`)
	advertised, err = strictDASLInvalidGrammarInProperty(withExtension)
	if err != nil || !advertised {
		t.Fatalf("extension advertised = %v, err = %v", advertised, err)
	}
	empty := strictDASLInvalidReferenceXML(t, `<D:supported-query-grammar-set xmlns:D="DAV:"><D:supported-query-grammar><D:grammar/></D:supported-query-grammar></D:supported-query-grammar-set>`)
	if _, err := strictDASLInvalidGrammarInProperty(empty); err == nil {
		t.Error("empty grammar was accepted")
	}
}

func TestStrictDASLInvalidBodyReference(t *testing.T) {
	body := strictDASLInvalidBasicsearchBody([]strictDASLInvalidScope{{href: "http://example.com/dav/a", depth: "0"}, {href: "http://example.com/dav/b", depth: "0"}})
	root := strictDASLInvalidReferenceXML(t, string(body))
	basic := strictXMLFirst(root, davNamespace, "basicsearch")
	from := strictXMLFirst(basic, davNamespace, "from")
	scopes := strictXMLChildren(from, davNamespace, "scope")
	if len(scopes) != 2 {
		t.Fatalf("basicsearch scopes = %d, want two", len(scopes))
	}
	for _, scope := range scopes {
		if depth := strictXMLText(strictXMLFirst(scope, davNamespace, "depth")); depth != "0" {
			t.Errorf("depth = %q, want 0", depth)
		}
	}
	selectNode := strictXMLFirst(basic, davNamespace, "select")
	prop := strictXMLFirst(selectNode, davNamespace, "prop")
	if strictXMLFirst(prop, davNamespace, "resourcetype") == nil {
		t.Error("select omitted resourcetype")
	}
	invalid := strictDASLInvalidReferenceXML(t, string(strictDASLInvalidBasicsearchBody([]strictDASLInvalidScope{{href: "/dav/a", depth: "2"}})))
	invalidBasic := strictXMLFirst(invalid, davNamespace, "basicsearch")
	invalidFrom := strictXMLFirst(invalidBasic, davNamespace, "from")
	invalidScope := strictXMLFirst(invalidFrom, davNamespace, "scope")
	if depth := strictXMLText(strictXMLFirst(invalidScope, davNamespace, "depth")); depth != "2" {
		t.Errorf("invalid depth = %q, want 2", depth)
	}
	grammar := strictDASLInvalidReferenceXML(t, string(strictDASLInvalidGrammarBody()))
	children := strictXMLChildren(grammar, strictDASLInvalidGrammarSpace, strictDASLInvalidGrammarLocal)
	if len(children) != 1 || strictXMLFirst(grammar, davNamespace, "basicsearch") != nil {
		t.Errorf("grammar body children = %d", len(children))
	}
}

func TestStrictDASLInvalidRegistrationReference(t *testing.T) {
	runner := harness.New(harness.Options{})
	Register(runner)
	found := 0
	for _, group := range runner.Groups() {
		for _, registered := range group.Cases {
			if registered.ID != strictDASLInvalidCaseID {
				continue
			}
			found++
			if group.Name != "strict-dasl" || registered.Group != "strict-dasl" || registered.Kind != harness.Negative || registered.Run == nil {
				t.Fatalf("unexpected registration group = %s case = %+v", group.Name, registered)
			}
			features := strictDASLInvalidFeatures()
			if !registered.RequiresFunc(features) || !features.Requires(registered.Requires...) {
				t.Fatal("complete DASL features did not satisfy the registration gate")
			}
			withoutToken := strictDASLInvalidFeatures()
			withoutToken.DAVTokens = map[string]bool{}
			if withoutToken.Requires(registered.Requires...) {
				t.Fatal("registration gate accepted a missing basicsearch token")
			}
			withoutDASL := strictDASLInvalidFeatures()
			withoutDASL.HasDASL = false
			if registered.RequiresFunc(withoutDASL) {
				t.Fatal("registration gate accepted HasDASL=false")
			}
		}
	}
	if found != 1 {
		t.Fatalf("registered %d 19f.7 cases, want exactly one", found)
	}
}
