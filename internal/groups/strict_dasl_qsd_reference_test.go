package groups

import (
	"encoding/xml"
	"errors"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

func strictDASLQSDReferenceXML(t *testing.T, body string) *strictXMLNode {
	t.Helper()
	root, err := strictParseXML([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func TestStrictDASLQSDHeaderReference(t *testing.T) {
	grammars, err := strictDASLHeaderGrammars([]string{
		" <DAV:basicsearch>, <urn:caldavtest:grammar>",
		"<DAV:basicsearch>\t, <http://example.com/grammar>",
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"DAV:basicsearch", "urn:caldavtest:grammar", "http://example.com/grammar"}
	if !reflect.DeepEqual(grammars, want) {
		t.Fatalf("grammars = %q, want %q", grammars, want)
	}
	for _, value := range []string{
		"DAV:basicsearch",
		"<DAV:basicsearch",
		"<>",
		"</relative>",
		"<http://exa mple.com/grammar>",
		"<DAV:basicsearch> junk",
		"<DAV:basicsearch> <urn:caldavtest:grammar>",
		"<http://[::1>",
	} {
		t.Run(value, func(t *testing.T) {
			if _, err := strictDASLHeaderGrammars([]string{value}); err == nil {
				t.Fatalf("invalid DASL header %q was accepted", value)
			}
		})
	}
}

func TestStrictDASLQSDSchemaReference(t *testing.T) {
	root := strictDASLQSDReferenceXML(t, `<D:response xmlns:D="DAV:" xmlns:X="urn:caldavtest:extension"><D:query-schema><X:query/><D:basicsearchschema><D:properties><X:properties/><D:propdesc><X:description/><D:prop><D:displayname/><D:getcontentlength/></D:prop><D:searchable/></D:propdesc></D:properties><X:middle/><D:operators><D:opdesc><D:like/><X:operator/><D:operand-property/><D:operand-literal/></D:opdesc><D:opdesc allow-pcdata="yes"><D:contains/></D:opdesc></D:operators></D:basicsearchschema></D:query-schema></D:response>`)
	schema, err := strictDASLParseSchema(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(schema.properties) != 2 || len(schema.operators) != 2 {
		t.Fatalf("schema has %d properties and %d operators", len(schema.properties), len(schema.operators))
	}
	for _, property := range schema.properties {
		if !property.searchable || property.selectable || property.sortable || property.caseless {
			t.Errorf("unexpected capabilities for %s: %+v", property.name.local, property)
		}
		space, local, present := strictDASLDatatype(property)
		if present || space != strictDASLXMLSchema || local != "string" {
			t.Errorf("default datatype = %s %s present %v", space, local, present)
		}
	}
	like := schema.operators[0]
	if like.name.local != "like" || like.allowPCData || !reflect.DeepEqual(like.operands, []string{"operand-property", "operand-literal"}) {
		t.Errorf("like description = %+v", like)
	}
	contains := schema.operators[1]
	if contains.name.local != "contains" || !contains.allowPCData || len(contains.operands) != 0 {
		t.Errorf("contains description = %+v", contains)
	}
	anyOther := strictDASLQSDReferenceXML(t, `<D:propdesc xmlns:D="DAV:"><D:any-other-property/><D:caseless/></D:propdesc>`)
	properties, err := strictDASLParsePropdesc(anyOther)
	if err != nil || len(properties) != 1 || !properties[0].anyOther || !properties[0].caseless {
		t.Fatalf("any-other-property = %+v, err = %v", properties, err)
	}
	extendedDatatype := strictDASLQSDReferenceXML(t, `<D:propdesc xmlns:D="DAV:" xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:X="urn:caldavtest:extension"><D:prop><D:displayname/></D:prop><D:datatype><xs:string/><X:metadata/></D:datatype><D:searchable><X:metadata/></D:searchable></D:propdesc>`)
	extendedProperties, err := strictDASLParsePropdesc(extendedDatatype)
	if err != nil || len(extendedProperties) != 1 || !extendedProperties[0].searchable {
		t.Fatalf("extended datatype = %+v, err = %v", extendedProperties, err)
	}
	_, local, present := strictDASLDatatype(extendedProperties[0])
	if !present || local != "string" {
		t.Fatalf("extended datatype hint = %s present %v", local, present)
	}
	extensionOperator := strictDASLQSDReferenceXML(t, `<D:opdesc xmlns:D="DAV:" xmlns:X="urn:caldavtest:extension"><X:operator/><X:metadata/><D:operand-property><X:metadata/></D:operand-property></D:opdesc>`)
	operator, err := strictDASLParseOperator(extensionOperator)
	if err != nil || operator.name.space != "urn:caldavtest:extension" || !reflect.DeepEqual(operator.operands, []string{"operand-property"}) {
		t.Fatalf("extension operator = %+v, err = %v", operator, err)
	}
}

func TestStrictDASLQSDMalformedDescriptions(t *testing.T) {
	for _, test := range []struct {
		name string
		body string
		want string
	}{
		{name: "unknown-propdesc-element", body: `<D:propdesc xmlns:D="DAV:"><D:prop><D:displayname/></D:prop><D:unknown/></D:propdesc>`, want: "unknown DAV element"},
		{name: "duplicate-capability", body: `<D:propdesc xmlns:D="DAV:"><D:prop><D:displayname/></D:prop><D:searchable/><D:searchable/></D:propdesc>`, want: "2 searchable"},
		{name: "nonempty-capability", body: `<D:propdesc xmlns:D="DAV:"><D:prop><D:displayname/></D:prop><D:searchable>yes</D:searchable></D:propdesc>`, want: "must be empty"},
		{name: "empty-prop", body: `<D:propdesc xmlns:D="DAV:"><D:prop/></D:propdesc>`, want: "prop is empty"},
		{name: "nonempty-property", body: `<D:propdesc xmlns:D="DAV:"><D:prop><D:displayname>text</D:displayname></D:prop></D:propdesc>`, want: "must be empty"},
		{name: "empty-datatype", body: `<D:propdesc xmlns:D="DAV:"><D:prop><D:displayname/></D:prop><D:datatype/></D:propdesc>`, want: "requires an XML element"},
		{name: "dav-datatype-child", body: `<D:propdesc xmlns:D="DAV:"><D:prop><D:displayname/></D:prop><D:datatype><D:string/></D:datatype></D:propdesc>`, want: "invalid DAV child"},
		{name: "nonempty-any-other", body: `<D:propdesc xmlns:D="DAV:"><D:any-other-property>text</D:any-other-property></D:propdesc>`, want: "must be empty"},
		{name: "two-property-choices", body: `<D:propdesc xmlns:D="DAV:"><D:prop><D:displayname/></D:prop><D:any-other-property/></D:propdesc>`, want: "exactly one prop"},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := strictDASLParsePropdesc(strictDASLQSDReferenceXML(t, test.body))
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %v, want substring %q", err, test.want)
			}
		})
	}
	for _, test := range []struct {
		name string
		body string
		want string
	}{
		{name: "missing-operator", body: `<D:opdesc xmlns:D="DAV:"/>`, want: "omitted its operator"},
		{name: "operand-as-operator", body: `<D:opdesc xmlns:D="DAV:"><D:operand-property/></D:opdesc>`, want: "omitted its operator"},
		{name: "nonempty-operator", body: `<D:opdesc xmlns:D="DAV:"><D:like>text</D:like></D:opdesc>`, want: "must be empty"},
		{name: "unknown-operand", body: `<D:opdesc xmlns:D="DAV:"><D:like/><D:operand-unknown/></D:opdesc>`, want: "unknown operand"},
		{name: "invalid-pcdata", body: `<D:opdesc xmlns:D="DAV:" allow-pcdata="maybe"><D:contains/></D:opdesc>`, want: "invalid allow-pcdata"},
		{name: "nonempty-operand", body: `<D:opdesc xmlns:D="DAV:"><D:like/><D:operand-property>text</D:operand-property></D:opdesc>`, want: "invalid operand"},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := strictDASLParseOperator(strictDASLQSDReferenceXML(t, test.body))
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %v, want substring %q", err, test.want)
			}
		})
	}
}

func TestStrictDASLQSDMalformedSchema(t *testing.T) {
	for _, test := range []struct {
		name string
		body string
		want string
	}{
		{name: "missing-query-schema", body: `<D:response xmlns:D="DAV:"/>`, want: "exactly one DAV:query-schema"},
		{name: "unknown-query-schema-child", body: `<D:response xmlns:D="DAV:"><D:query-schema><D:unknown/></D:query-schema></D:response>`, want: "unknown DAV element"},
		{name: "duplicate-basicsearchschema", body: `<D:response xmlns:D="DAV:"><D:query-schema><D:basicsearchschema/><D:basicsearchschema/></D:query-schema></D:response>`, want: "exactly one basicsearchschema"},
		{name: "reversed-sections", body: `<D:response xmlns:D="DAV:"><D:query-schema><D:basicsearchschema><D:operators/><D:properties/></D:basicsearchschema></D:query-schema></D:response>`, want: "ordered properties and operators"},
		{name: "duplicate-section", body: `<D:response xmlns:D="DAV:"><D:query-schema><D:basicsearchschema><D:properties/><D:properties/><D:operators/></D:basicsearchschema></D:query-schema></D:response>`, want: "ordered properties and operators"},
		{name: "unknown-section", body: `<D:response xmlns:D="DAV:"><D:query-schema><D:basicsearchschema><D:properties/><D:operators/><D:unknown/></D:basicsearchschema></D:query-schema></D:response>`, want: "unknown DAV element"},
		{name: "unknown-property-description", body: `<D:response xmlns:D="DAV:"><D:query-schema><D:basicsearchschema><D:properties><D:unknown/></D:properties><D:operators/></D:basicsearchschema></D:query-schema></D:response>`, want: "properties has unknown DAV element"},
		{name: "unknown-operator-description", body: `<D:response xmlns:D="DAV:"><D:query-schema><D:basicsearchschema><D:properties/><D:operators><D:unknown/></D:operators></D:basicsearchschema></D:query-schema></D:response>`, want: "operators has unknown DAV element"},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := strictDASLParseSchema(strictDASLQSDReferenceXML(t, test.body))
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %v, want substring %q", err, test.want)
			}
		})
	}
}

func strictDASLQSDReferenceProperty(space, local, datatype string, caseless bool) strictDASLProperty {
	property := strictDASLProperty{name: strictPrincipalSearchProperty{space: space, local: local, prefix: "X"}, caseless: caseless}
	if datatype != "" {
		property.datatype = &strictXMLNode{Name: xml.Name{Space: davNamespace, Local: "datatype"}, Children: []*strictXMLNode{{Name: xml.Name{Space: strictDASLXMLSchema, Local: datatype}}}}
	}
	return property
}

func TestStrictDASLQSDDatatypeReference(t *testing.T) {
	integer := strictDASLQSDReferenceProperty("urn:caldavtest:property", "integer", "integer", false)
	decimal := strictDASLQSDReferenceProperty("urn:caldavtest:property", "decimal", "decimal", false)
	boolean := strictDASLQSDReferenceProperty("urn:caldavtest:property", "boolean", "boolean", false)
	date := strictDASLQSDReferenceProperty("urn:caldavtest:property", "date", "date", false)
	dateTime := strictDASLQSDReferenceProperty("urn:caldavtest:property", "dateTime", "dateTime", false)
	length := strictDASLQSDReferenceProperty(davNamespace, "getcontentlength", "nonNegativeInteger", false)
	displayname := strictDASLQSDReferenceProperty(davNamespace, "displayname", "string", true)
	unknown := strictDASLQSDReferenceProperty("urn:caldavtest:property", "unknown", "unknown", false)
	duration := strictDASLQSDReferenceProperty("urn:caldavtest:property", "duration", "duration", false)
	for _, test := range []struct {
		name     string
		property strictDASLProperty
		left     string
		right    string
		want     int
		ok       bool
	}{
		{name: "integer-leading-zero", property: integer, left: "02", right: "2", want: 0, ok: true},
		{name: "content-length-numeric", property: length, left: "2", right: "10", want: -1, ok: true},
		{name: "decimal", property: decimal, left: "2.5", right: "10", want: -1, ok: true},
		{name: "boolean", property: boolean, left: "false", right: "true", want: -1, ok: true},
		{name: "date", property: date, left: "2024-01-01", right: "2024-01-02", want: -1, ok: true},
		{name: "datetime-instants", property: dateTime, left: "2024-01-01T00:00:00Z", right: "2023-12-31T19:00:00-05:00", want: 0, ok: true},
		{name: "caseless-string", property: displayname, left: "Beta", right: "alpha", want: 1, ok: true},
		{name: "unknown", property: unknown, left: "2", right: "10", ok: false},
		{name: "unsupported-duration", property: duration, left: "P1D", right: "P2D", ok: false},
		{name: "invalid-integer", property: integer, left: "x", right: "2", ok: false},
	} {
		t.Run(test.name, func(t *testing.T) {
			comparison, ok := strictDASLCompare(test.property, test.left, test.right)
			if ok != test.ok || ok && (comparison > 0) != (test.want > 0) || ok && (comparison < 0) != (test.want < 0) || ok && (comparison == 0) != (test.want == 0) {
				t.Fatalf("comparison = %d, %v, want sign %d, %v", comparison, ok, test.want, test.ok)
			}
		})
	}
	fixturesOut := []strictDASLFixture{{path: "/a"}, {path: "/b"}, {path: "/c"}}
	values := map[string]string{"/a": "02", "/b": "2", "/c": "10"}
	matching, ok := strictDASLDatatypeMatchingSet(fixturesOut, values, integer, "2")
	if !ok || !reflect.DeepEqual(matching, map[string]bool{"/a": true, "/b": true}) {
		t.Fatalf("datatype matching set = %v, %v", matching, ok)
	}
	if usable, err := strictDASLValidateDatatype(unknown); err != nil || usable {
		t.Fatalf("unknown datatype usable = %v, err = %v", usable, err)
	}
	if usable, err := strictDASLValidateDatatype(integer); err != nil || !usable {
		t.Fatalf("integer datatype usable = %v, err = %v", usable, err)
	}
	if _, err := strictDASLValidateDatatype(strictDASLQSDReferenceProperty(davNamespace, "getcontentlength", "string", false)); err == nil {
		t.Error("getcontentlength accepted a string datatype hint")
	}
	if _, err := strictDASLValidateDatatype(strictDASLQSDReferenceProperty(davNamespace, "displayname", "integer", false)); err == nil {
		t.Error("displayname accepted an integer datatype hint")
	}
	if _, err := strictDASLValidateDatatype(strictDASLQSDReferenceProperty("urn:caldavtest:property", "integer", "integer", true)); err == nil {
		t.Error("integer property accepted caseless behavior")
	}
}

func TestStrictDASLQSDHREFReference(t *testing.T) {
	cl, err := client.New(config.ClientConfig{Server: "http://example.com/dav/root"})
	if err != nil {
		t.Fatal(err)
	}
	response := &client.Response{URL: &url.URL{Scheme: "http", Host: "example.com", Path: "/dav/root"}}
	for _, test := range []struct {
		raw  string
		want string
	}{
		{raw: "/dav/child", want: "/dav/child"},
		{raw: "child", want: "/dav/child"},
		{raw: "http://example.com/dav/absolute", want: "/dav/absolute"},
		{raw: "HTTP://EXAMPLE.COM/dav/uppercase", want: "/dav/uppercase"},
	} {
		resolved, err := strictDASLResolveHREF(cl, response, test.raw)
		if err != nil || resolved != test.want {
			t.Errorf("resolve %q = %q, %v, want %q", test.raw, resolved, err, test.want)
		}
	}
	if _, err := strictDASLResolveHREF(cl, response, "http://other.invalid/dav/child"); !errors.Is(err, fixtures.ErrUnsupported) {
		t.Fatalf("cross-origin error = %v, want ErrUnsupported", err)
	}
	for _, raw := range []string{"http://user@example.com/dav/child", "/dav/child?signature=secret", "/dav/child?", "/dav/child#fragment"} {
		if _, err := strictDASLResolveHREF(cl, response, raw); err == nil {
			t.Errorf("unsafe href %q was accepted", raw)
		}
	}
}

func TestStrictDASLQSDGrammarReference(t *testing.T) {
	target := strictDASLQSDReferenceXML(t, `<D:response xmlns:D="DAV:" xmlns:X="urn:caldavtest:extension"><D:propstat><D:prop><D:supported-query-grammar-set><D:supported-query-grammar><D:grammar><D:basicsearch/><X:metadata/></D:grammar></D:supported-query-grammar></D:supported-query-grammar-set><D:supported-method-set><D:supported-method name="SEARCH"/></D:supported-method-set></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`)
	basic, search, err := strictDASLParseGrammarSet(target)
	if err != nil || !basic || !search {
		t.Fatalf("grammar set basic = %v search = %v err = %v", basic, search, err)
	}
	extensionOnly := strictDASLQSDReferenceXML(t, `<D:response xmlns:D="DAV:" xmlns:X="urn:caldavtest:extension"><D:propstat><D:prop><D:supported-query-grammar-set><D:supported-query-grammar><D:grammar><X:basicsearch/></D:grammar></D:supported-query-grammar></D:supported-query-grammar-set></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`)
	basic, search, err = strictDASLParseGrammarSet(extensionOnly)
	if err != nil || basic || search {
		t.Fatalf("extension grammar basic = %v search = %v err = %v", basic, search, err)
	}
	missing := strictDASLQSDReferenceXML(t, `<D:response xmlns:D="DAV:"/>`)
	basic, search, err = strictDASLParseGrammarSet(missing)
	if err != nil || basic || search {
		t.Fatalf("missing grammar set basic = %v search = %v err = %v", basic, search, err)
	}
	malformed := strictDASLQSDReferenceXML(t, `<D:response xmlns:D="DAV:"><D:propstat><D:prop><D:supported-query-grammar-set><D:supported-query-grammar><D:grammar/></D:supported-query-grammar></D:supported-query-grammar-set></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`)
	if _, _, err := strictDASLParseGrammarSet(malformed); err == nil {
		t.Error("empty grammar was accepted")
	}
	if !strictDASLErrorHas([]byte(`<D:error xmlns:D="DAV:"><D:search-grammar-discovery-supported/></D:error>`), "search-grammar-discovery-supported") {
		t.Error("direct QSD refusal error was not recognized")
	}
	if strictDASLErrorHas([]byte(`<D:error xmlns:D="DAV:"><D:wrapper><D:search-grammar-discovery-supported/></D:wrapper></D:error>`), "search-grammar-discovery-supported") {
		t.Error("nested QSD refusal error was treated as direct")
	}
}

func TestStrictDASLQSDRegistrationReference(t *testing.T) {
	runner := harness.New(harness.Options{})
	Register(runner)
	found := 0
	for _, group := range runner.Groups() {
		for _, registered := range group.Cases {
			if registered.ID != strictDASLQSDCaseID {
				continue
			}
			found++
			if group.Name != "strict-dasl" || registered.Group != "strict-dasl" || registered.Kind != harness.Positive || registered.Run == nil {
				t.Fatalf("unexpected registration group = %s case = %+v", group.Name, registered)
			}
			features := strictDASLQSDFeatures()
			if !registered.RequiresFunc(features) || !features.Requires(registered.Requires...) {
				t.Fatal("complete DASL features did not satisfy the registration gate")
			}
			withoutToken := strictDASLQSDFeatures()
			withoutToken.DAVTokens = map[string]bool{}
			if withoutToken.Requires(registered.Requires...) {
				t.Fatal("registration gate accepted a missing basicsearch token")
			}
			withoutDASL := strictDASLQSDFeatures()
			withoutDASL.HasDASL = false
			if registered.RequiresFunc(withoutDASL) {
				t.Fatal("registration gate accepted HasDASL=false")
			}
		}
	}
	if found != 1 {
		t.Fatalf("registered %d 19f.5 cases, want exactly one", found)
	}
}

func TestStrictDASLQSDWildcardReference(t *testing.T) {
	for _, test := range []struct {
		value   string
		pattern string
		fold    bool
		want    bool
	}{
		{value: "Beta", pattern: "Beta", want: true},
		{value: "Beta", pattern: "beta", fold: true, want: true},
		{value: "Beta", pattern: "beta", want: false},
		{value: "alpha.txt", pattern: "%.txt", want: true},
		{value: "alpha.txt", pattern: "alpha.tx_", want: true},
		{value: "alpha.txt", pattern: "alpha._", want: false},
		{value: "ab", pattern: "a%b", want: true},
		{value: "ab", pattern: "a_b", want: false},
	} {
		if got := strictDASLQSDFakeWildcard(test.value, test.pattern, test.fold); got != test.want {
			t.Errorf("wildcard %q %q fold %v = %v, want %v", test.value, test.pattern, test.fold, got, test.want)
		}
	}
}
