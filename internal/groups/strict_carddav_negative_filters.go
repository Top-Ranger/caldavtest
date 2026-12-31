package groups

import (
	"context"
	"fmt"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

type strictCardNegativeFixture struct {
	Addressbook string
	Version     string
	Matching    []strictCardReportCard
	Extension   strictCardReportCard
}

type strictCardInvalidProbe struct {
	name  string
	query []byte
}

type strictCardValidLimitProbe struct {
	name  string
	value string
	limit int
}

func strictCardNegativeCreateFixture(ctx context.Context, t *harness.T, name string) (*strictCardNegativeFixture, error) {
	addressbook, err := strictCardReportCreateAddressbook(ctx, t, name)
	if err != nil {
		return nil, err
	}
	version, err := strictCardReportVersion(ctx, t, addressbook)
	if err != nil {
		return nil, err
	}
	fixture := &strictCardNegativeFixture{Addressbook: addressbook, Version: version}
	for _, card := range []struct {
		name string
		fn   string
	}{{"limit-alpha", "Limit Alpha"}, {"limit-beta", "Limit Beta"}} {
		created, err := strictCardReportPutCard(ctx, t, addressbook, version, card.name, card.fn)
		if err != nil {
			return nil, err
		}
		fixture.Matching = append(fixture.Matching, created)
	}
	extension := strictCardFilterCard{
		Name: "extension", FN: "Other",
		Properties: []strictCardFilterProperty{
			{Name: "X-CALDAVTEST-FILTER", Value: "needle"},
			{Name: "EMAIL", Parameters: [][2]string{{"X-CALDAVTEST-PARAM", "needle"}}, Value: "extension@example.com"},
		},
	}
	random := t.Fixtures.RNG().Uint64()
	uid := fmt.Sprintf("strict-card-negative-extension-%x@caldavtest.local", random)
	if version == "4.0" {
		uid = fmt.Sprintf("urn:caldavtest:card-negative:%x", random)
	}
	path := fixtures.JoinPath(addressbook, "extension.vcf")
	contentType := strictExtensionVCard3MediaType
	if version == "4.0" {
		contentType = strictExtensionVCard4MediaType
	}
	stored, err := strictExtensionPutAccept(ctx, t, path, contentType, "text/vcard; version="+version, strictCardFilterCardBody(version, uid, extension), "CardDAV negative filter extension fixture")
	if err != nil {
		return nil, err
	}
	extensionProperties := strictExtensionProperties(stored, "VCARD", "X-CALDAVTEST-FILTER")
	if len(extensionProperties) != 1 || extensionProperties[0].Value != "needle" {
		t.Errorf("negative filter extension property was not preserved: %+v", extensionProperties)
	}
	emailProperties := strictExtensionProperties(stored, "VCARD", "EMAIL")
	parameterPreserved := false
	for _, property := range emailProperties {
		if property.Parameters["X-CALDAVTEST-PARAM"] == "needle" {
			parameterPreserved = true
		}
	}
	if !parameterPreserved {
		t.Errorf("negative filter extension parameter was not preserved: %+v", emailProperties)
	}
	fixture.Extension = strictCardReportCard{Path: path, FN: extension.FN}
	return fixture, nil
}

func strictCardNegativeBaseFilter() string {
	return `<C:filter><C:prop-filter name="FN"><C:text-match match-type="contains">Limit</C:text-match></C:prop-filter></C:filter>`
}

func strictCardNegativeQuery(filter, limit string) []byte {
	return []byte(`<?xml version="1.0" encoding="utf-8"?><C:addressbook-query xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:carddav"><D:prop><D:getetag/><C:address-data/></D:prop>` + filter + limit + `</C:addressbook-query>`)
}

func strictCardNegativeReport(ctx context.Context, t *harness.T, fixture *strictCardNegativeFixture, query []byte) (*client.Response, error) {
	return t.Fixtures.Request(ctx, "REPORT", fixture.Addressbook, query, map[string]string{"Depth": "1"})
}

func strictCardNegativePaths(cards []strictCardReportCard) []string {
	paths := make([]string, 0, len(cards))
	for _, card := range cards {
		paths = append(paths, card.Path)
	}
	return paths
}

func strictCardNegativeNoResults(t *harness.T, label string, body []byte) bool {
	root, err := strictParseXML(body)
	if err != nil {
		return true
	}
	valid := true
	if strictXMLDescendant(root, davNamespace, "response") != nil {
		t.Errorf("%s: rejection contained a DAV:response", label)
		valid = false
	}
	if strictXMLDescendant(root, carddavNamespace, "address-data") != nil {
		t.Errorf("%s: rejection contained address-data", label)
		valid = false
	}
	return valid
}

func strictCardInvalidProbes() []strictCardInvalidProbe {
	base := strictCardNegativeBaseFilter()
	probes := []strictCardInvalidProbe{}
	for _, probe := range []struct {
		name   string
		filter string
	}{
		{name: "filter-test-bogus", filter: strings.Replace(base, `<C:filter>`, `<C:filter test="bogus">`, 1)},
		{name: "filter-test-empty", filter: strings.Replace(base, `<C:filter>`, `<C:filter test="">`, 1)},
		{name: "filter-test-uppercase", filter: strings.Replace(base, `<C:filter>`, `<C:filter test="ANYOF">`, 1)},
		{name: "prop-test-bogus", filter: strings.Replace(base, `name="FN"`, `name="FN" test="bogus"`, 1)},
		{name: "prop-test-empty", filter: strings.Replace(base, `name="FN"`, `name="FN" test=""`, 1)},
		{name: "prop-test-uppercase", filter: strings.Replace(base, `name="FN"`, `name="FN" test="ALLOF"`, 1)},
		{name: "match-type-bogus", filter: strings.Replace(base, `match-type="contains"`, `match-type="bogus"`, 1)},
		{name: "match-type-empty", filter: strings.Replace(base, `match-type="contains"`, `match-type=""`, 1)},
		{name: "match-type-uppercase", filter: strings.Replace(base, `match-type="contains"`, `match-type="EQUALS"`, 1)},
		{name: "match-type-whitespace", filter: strings.Replace(base, `match-type="contains"`, `match-type="contains "`, 1)},
		{name: "negate-bogus", filter: strings.Replace(base, `match-type="contains"`, `match-type="contains" negate-condition="bogus"`, 1)},
		{name: "negate-empty", filter: strings.Replace(base, `match-type="contains"`, `match-type="contains" negate-condition=""`, 1)},
		{name: "negate-uppercase", filter: strings.Replace(base, `match-type="contains"`, `match-type="contains" negate-condition="YES"`, 1)},
		{name: "prop-name-missing", filter: `<C:filter><C:prop-filter><C:text-match>Limit</C:text-match></C:prop-filter></C:filter>`},
		{name: "param-name-missing", filter: `<C:filter><C:prop-filter name="EMAIL"><C:param-filter><C:text-match>WORK</C:text-match></C:param-filter></C:prop-filter></C:filter>`},
	} {
		probes = append(probes, strictCardInvalidProbe{name: probe.name, query: strictCardNegativeQuery(probe.filter, "")})
	}
	for _, value := range []string{"", "-1", "+1", "1.0", "abc", " 1", "1 ", "1 0", "１"} {
		probes = append(probes, strictCardInvalidProbe{name: "nresults-" + value, query: strictCardNegativeQuery(base, `<C:limit><C:nresults>`+xmlEsc(value)+`</C:nresults></C:limit>`)})
	}
	probes = append(probes,
		strictCardInvalidProbe{name: "limit-missing-nresults", query: strictCardNegativeQuery(base, `<C:limit/>`)},
		strictCardInvalidProbe{name: "limit-multiple-nresults", query: strictCardNegativeQuery(base, `<C:limit><C:nresults>1</C:nresults><C:nresults>2</C:nresults></C:limit>`)},
		strictCardInvalidProbe{name: "limit-wrong-namespace", query: strictCardNegativeQuery(base, `<C:limit><D:nresults>1</D:nresults></C:limit>`)},
	)
	return probes
}

func strictCardValidLimitProbes(matching int) []strictCardValidLimitProbe {
	return []strictCardValidLimitProbe{
		{name: "zero", value: "0", limit: 0},
		{name: "one", value: "1", limit: 1},
		{name: "leading-zeros", value: "0001", limit: 1},
		{name: "large-unsigned", value: "999999999999999999999999", limit: matching},
	}
}

func strictCardValidLimitValidate(t *harness.T, label string, resp *client.Response, fixture *strictCardNegativeFixture, limit int) bool {
	if !strictExpectStatus(t, label, resp, 207) {
		return false
	}
	root, err := strictParseXML(resp.Body)
	if err != nil {
		t.Errorf("%s: malformed multistatus: %v", label, err)
		return false
	}
	if root.Name.Space != davNamespace || root.Name.Local != "multistatus" {
		t.Errorf("%s: response root = {%s}%s, want DAV:multistatus", label, root.Name.Space, root.Name.Local)
		return false
	}
	expected := map[string]bool{}
	for _, card := range fixture.Matching {
		expected[strictHrefPath(card.Path)] = true
	}
	collection := strictHrefPath("/" + strings.TrimPrefix(fixture.Addressbook, "/"))
	seen := map[string]bool{}
	var objects []string
	var requestResponse *strictXMLNode
	truncated := false
	valid := true
	for _, response := range strictXMLChildren(root, davNamespace, "response") {
		href := strictXMLText(strictXMLFirst(response, davNamespace, "href"))
		path := strictHrefPath(href)
		if seen[path] {
			t.Errorf("%s: duplicate response href %q", label, href)
			valid = false
			continue
		}
		seen[path] = true
		if path == collection {
			if requestResponse != nil {
				t.Errorf("%s: duplicate request-URI response", label)
				valid = false
			}
			requestResponse = response
			status := strictXMLText(strictXMLFirst(response, davNamespace, "status"))
			code, statusErr := dav.StatusCode(status)
			if statusErr != nil || code != 507 {
				t.Errorf("%s: request-URI status = %q, want 507 for truncation", label, status)
				valid = false
			}
			truncated = true
			continue
		}
		if !expected[path] {
			t.Errorf("%s: unexpected response href %q", label, href)
			valid = false
			continue
		}
		if strictXMLProperty(response, carddavNamespace, "address-data", 200) == nil {
			t.Errorf("%s: matching response %q lacks successful address-data", label, href)
			valid = false
		}
		objects = append(objects, path)
	}
	if truncated {
		if len(objects) > limit {
			t.Errorf("%s: truncated result contains %d objects, limit %d", label, len(objects), limit)
			valid = false
		}
		errorNode := strictXMLDescendant(requestResponse, davNamespace, "error")
		if errorNode == nil || strictXMLFirst(errorNode, davNamespace, "number-of-matches-within-limits") == nil {
			t.Notef("SHOULD: %s request-URI 507 omitted DAV:number-of-matches-within-limits", label)
		}
	} else {
		if requestResponse != nil {
			t.Errorf("%s: request-URI response appeared without truncation", label)
			valid = false
		}
		if len(objects) != len(expected) {
			t.Errorf("%s: complete result contains %d objects, want %d", label, len(objects), len(expected))
			valid = false
		}
		for path := range expected {
			if !seen[path] {
				t.Errorf("%s: complete result omitted %s", label, path)
				valid = false
			}
		}
	}
	return valid
}

func strictRunCardInvalidFilters(ctx context.Context, t *harness.T) error {
	fixture, err := strictCardNegativeCreateFixture(ctx, t, "strict-carddav-invalid-filters")
	if err != nil {
		return err
	}
	if _, err := strictCollationReport(ctx, t, fixture.Addressbook, strictCardNegativeQuery(strictCardNegativeBaseFilter(), ""), strictCardNegativePaths(fixture.Matching), "CardDAV invalid-filter standard control"); err != nil {
		return err
	}
	for _, probe := range strictCardValidLimitProbes(len(fixture.Matching)) {
		query := strictCardNegativeQuery(strictCardNegativeBaseFilter(), `<C:limit><C:nresults>`+probe.value+`</C:nresults></C:limit>`)
		resp, err := strictCardNegativeReport(ctx, t, fixture, query)
		if err != nil {
			return err
		}
		strictCardValidLimitValidate(t, "CardDAV valid nresults "+probe.name, resp, fixture, probe.limit)
	}
	for _, probe := range strictCardInvalidProbes() {
		resp, err := strictCardNegativeReport(ctx, t, fixture, probe.query)
		if err != nil {
			return err
		}
		label := "CardDAV invalid filter " + probe.name
		if strictNon2xx(t, label, resp) {
			strictCardNegativeNoResults(t, label, resp.Body)
		}
	}
	return nil
}

func registerStrictCardInvalidFilters(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-carddav-invalid-filters",
		Cases: []harness.Case{
			{
				ID: "19e.7a-carddav-invalid-filter-values", Group: "strict-carddav-invalid-filters", Kind: harness.Negative,
				Requires: []string{"addressbook"}, RequiresFunc: abRequired,
				Run: strictRunCardInvalidFilters,
			},
		},
	})
}
