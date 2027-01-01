package groups

import (
	"context"
	"fmt"
	"mime"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

type strictCardConversionFixture struct {
	Version string
	UID     string
	Path    string
	Body    []byte
}

func strictCardConversionProperties(version, uid string) []strictExtensionExpectedProperty {
	return []strictExtensionExpectedProperty{
		strictNonstandardCardProperty("VERSION", "", version, "", ""),
		strictNonstandardCardProperty("UID", "", uid, "", ""),
		strictNonstandardCardProperty("FN", "", "Conversion Alias", "", ""),
		strictNonstandardCardProperty("N", "", "Conversion;Alias;;;", "", ""),
		{Path: strictNonstandardCardPath(), Name: "EMAIL", Value: "conversion@example.com", Parameter: "TYPE", ParameterValue: "work", ParameterEqualFold: true},
		{Path: strictNonstandardCardPath(), Name: "X-CALDAVTEST-CONVERSION", Value: "conversion-value", Parameter: "X-CALDAVTEST-META", ParameterValue: "metadata"},
		{Path: strictNonstandardCardPath(), Name: "X-CALDAVTEST-GROUPED", Group: "ITEM1", Value: "group-value", Parameter: "TYPE", ParameterValue: "home", ParameterEqualFold: true},
	}
}

func strictCardConversionBody(version, uid string) []byte {
	lines := []string{
		"BEGIN:VCARD",
		"VERSION:" + version,
		"UID:" + uid,
		"fn:Conversion Alias",
		"N:Conversion;Alias;;;",
		"EMAIL;type=work:conversion@example.com",
		"X-CALDAVTEST-CONVERSION;X-CALDAVTEST-META=metadata:\r\n conversion-value",
		"item1.x-caldavtest-grouped;type=home:group-value",
		"END:VCARD",
	}
	return []byte(strings.Join(lines, "\r\n") + "\r\n")
}

func strictCardConversionMediaType(t *harness.T, label, contentType, target string) bool {
	mediaType, parameters, err := mime.ParseMediaType(contentType)
	if err != nil {
		t.Errorf("%s: invalid Content-Type %q: %v", label, contentType, err)
		return false
	}
	version := parameters["version"]
	if version == "" {
		version = "3.0"
	}
	valid := true
	if !strings.EqualFold(mediaType, "text/vcard") {
		t.Errorf("%s: media type = %q, want text/vcard", label, mediaType)
		valid = false
	}
	if version != target {
		t.Errorf("%s: media type version = %q, want %s", label, version, target)
		valid = false
	}
	return valid
}

func strictCardConversionDataMediaType(t *harness.T, label string, data *strictXMLNode, target string) bool {
	contentType := strictXMLAttr(data, "", "content-type")
	if contentType == "" {
		contentType = "text/vcard"
	}
	mediaType, parameters, err := mime.ParseMediaType(contentType)
	if err != nil {
		t.Errorf("%s: invalid address-data content-type %q: %v", label, contentType, err)
		return false
	}
	attributeVersion := strictXMLAttr(data, "", "version")
	parameterVersion := parameters["version"]
	version := attributeVersion
	if version == "" {
		version = parameterVersion
	}
	if version == "" {
		version = "3.0"
	}
	valid := true
	if !strings.EqualFold(mediaType, "text/vcard") {
		t.Errorf("%s: address-data media type = %q, want text/vcard", label, mediaType)
		valid = false
	}
	if attributeVersion != "" && parameterVersion != "" && attributeVersion != parameterVersion {
		t.Errorf("%s: conflicting address-data versions %q and %q", label, attributeVersion, parameterVersion)
		valid = false
	}
	if version != target {
		t.Errorf("%s: address-data version = %q, want %s", label, version, target)
		valid = false
	}
	return valid
}

func strictCardConversionVerify(t *harness.T, label string, body []byte, target, uid string) bool {
	valid := true
	begins := 0
	ends := 0
	for _, line := range ical.Unfold(string(body)) {
		switch strings.ToUpper(strings.TrimSpace(line)) {
		case "BEGIN:VCARD":
			begins++
		case "END:VCARD":
			ends++
		}
	}
	if begins != 1 || ends != 1 {
		t.Errorf("%s: VCARD BEGIN/END counts = %d/%d, want 1/1", label, begins, ends)
		valid = false
	}
	want := strictCardConversionProperties(target, uid)
	if !strictExtensionExpectProperties(t, label, body, want, false) {
		valid = false
	}
	selectedCounts := make([]int, len(want))
	addedProdid := false
	for _, property := range strictExtensionContentProperties(body) {
		selected := false
		for i, expected := range want {
			if strictExtensionSameIdentity(property, expected) {
				selected = true
				selectedCounts[i]++
			}
		}
		if selected {
			continue
		}
		if property.Group == "" && property.Name == "PRODID" && property.Value != "" && !addedProdid {
			addedProdid = true
			continue
		}
		t.Errorf("%s: unselected property %s was returned: %q", label, property.Name, property.Raw)
		valid = false
	}
	for i, expected := range want {
		if wantCount := strictExtensionIdentityCount(want, expected); selectedCounts[i] != wantCount {
			t.Errorf("%s: selected property %s count = %d, want %d", label, expected.Name, selectedCounts[i], wantCount)
			valid = false
		}
	}
	return valid
}

func strictCardConversionRefusal(t *harness.T, label string, resp *client.Response, response *strictXMLNode, source, target string) bool {
	if source == target {
		return false
	}
	if resp.Status == 207 && response != nil {
		errorNode := strictXMLFirst(response, davNamespace, "error")
		if errorNode == nil || strictXMLFirst(errorNode, carddavNamespace, "supported-address-data-conversion") == nil {
			return false
		}
		status := strictXMLText(strictXMLFirst(response, davNamespace, "status"))
		code, err := dav.StatusCode(status)
		if err != nil || code < 400 {
			t.Errorf("%s: conversion refusal has invalid response status %q", label, status)
		}
		if nodes := strictCardReportDataNodes(response); len(nodes) != 0 {
			t.Errorf("%s: conversion refusal leaked %d address-data elements", label, len(nodes))
		}
		t.Notef("%s: conversion not possible; server returned per-href HTTP %d with supported-address-data-conversion", label, code)
		return true
	}
	if resp.Status >= 200 && resp.Status < 300 {
		return false
	}
	root, err := strictParseXML(resp.Body)
	if err != nil || root == nil || root.Name.Space != davNamespace || root.Name.Local != "error" || strictXMLFirst(root, carddavNamespace, "supported-address-data-conversion") == nil {
		return false
	}
	if strictXMLDescendant(root, davNamespace, "response") != nil || strictXMLDescendant(root, carddavNamespace, "address-data") != nil {
		t.Errorf("%s: top-level conversion refusal leaked response or address-data content", label)
	}
	t.Notef("%s: conversion not possible; server returned HTTP %d with supported-address-data-conversion", label, resp.Status)
	return true
}

func strictCardConversionReportResponse(t *harness.T, label string, body []byte, path string) *strictXMLNode {
	root, err := strictParseXML(body)
	if err != nil {
		t.Errorf("%s: malformed REPORT response: %v", label, err)
		return nil
	}
	if root == nil || root.Name.Space != davNamespace || root.Name.Local != "multistatus" {
		t.Errorf("%s: REPORT response root is not DAV:multistatus", label)
		return nil
	}
	responses := strictXMLChildren(root, davNamespace, "response")
	if len(responses) != 1 {
		t.Errorf("%s: response count = %d, want exactly 1", label, len(responses))
		return nil
	}
	response := responses[0]
	href := strictXMLText(strictXMLFirst(response, davNamespace, "href"))
	if href == "" {
		t.Errorf("%s: response omitted DAV:href", label)
		return nil
	}
	if strictHrefPath(href) != strictHrefPath(path) {
		t.Errorf("%s: response href = %q, want %q", label, href, path)
		return nil
	}
	return response
}

func strictCardConversionVerifyReport(t *harness.T, label string, response *strictXMLNode, fixture *strictCardConversionFixture, target string) {
	if response == nil {
		return
	}
	if status := strictXMLText(strictXMLFirst(response, davNamespace, "status")); status != "" {
		code, err := dav.StatusCode(status)
		if err != nil || code < 200 || code >= 300 {
			t.Errorf("%s: successful target has response status %q", label, status)
		}
	}
	if strictXMLFirst(response, davNamespace, "error") != nil {
		t.Errorf("%s: successful target unexpectedly contains DAV:error", label)
	}
	nodes := strictCardReportDataNodes(response)
	data := strictXMLProperty(response, carddavNamespace, "address-data", 200)
	if len(nodes) != 1 || data == nil {
		t.Errorf("%s: successful address-data count = %d, want exactly one in a 200 propstat", label, len(nodes))
		return
	}
	strictCardConversionDataMediaType(t, label, data, target)
	strictCardConversionVerify(t, label, []byte(strictXMLText(data)), target, fixture.UID)
}

func strictCardConversionCreate(ctx context.Context, t *harness.T, fixture *strictCardConversionFixture) (bool, error) {
	t.Fixtures.Track(fixture.Path)
	contentType := strictExtensionVCard3MediaType
	if fixture.Version == "4.0" {
		contentType = strictExtensionVCard4MediaType
	}
	resp, err := t.Fixtures.Request(ctx, "PUT", fixture.Path, fixture.Body, map[string]string{"Content-Type": contentType})
	if err != nil {
		return false, err
	}
	label := "CardDAV conversion " + fixture.Version + " advertised storage"
	strictNoteStatus(t, label, resp)
	if resp.Status != 200 && resp.Status != 201 && resp.Status != 204 {
		t.Errorf("%s: HTTP %d, want 200, 201, or 204 for an advertised input format", label, resp.Status)
		return false, nil
	}
	return true, nil
}

func strictCardConversionGET(ctx context.Context, t *harness.T, fixture *strictCardConversionFixture, target string) error {
	accept := strictExtensionVCard3MediaType
	if target == "4.0" {
		accept = strictExtensionVCard4MediaType
	}
	resp, err := t.Fixtures.Request(ctx, "GET", fixture.Path, nil, map[string]string{"Accept": accept})
	if err != nil {
		return err
	}
	label := "CardDAV conversion GET " + fixture.Version + " to " + target
	strictNoteStatus(t, label, resp)
	if strictCardConversionRefusal(t, label, resp, nil, fixture.Version, target) {
		return nil
	}
	if resp.Status != 200 {
		t.Errorf("%s: HTTP %d, want 200 or an explicit cross-version conversion refusal", label, resp.Status)
		return nil
	}
	strictCardConversionMediaType(t, label, resp.Headers.Get("Content-Type"), target)
	strictCardConversionVerify(t, label, resp.Body, target, fixture.UID)
	return nil
}

func strictCardConversionReport(ctx context.Context, t *harness.T, addressbook string, fixture *strictCardConversionFixture, target, report string) error {
	depth := "1"
	if report == "addressbook-multiget" {
		depth = "0"
	}
	body := strictNonstandardCardReportBody(report, "", fixture.Path, fixture.UID, target)
	resp, err := t.Fixtures.Request(ctx, "REPORT", addressbook, body, map[string]string{"Depth": depth})
	if err != nil {
		return err
	}
	label := "CardDAV conversion " + report + " " + fixture.Version + " to " + target
	strictNoteStatus(t, label, resp)
	var response *strictXMLNode
	if resp.Status == 207 {
		response = strictCardConversionReportResponse(t, label, resp.Body, fixture.Path)
	}
	if strictCardConversionRefusal(t, label, resp, response, fixture.Version, target) {
		return nil
	}
	if resp.Status != 207 {
		t.Errorf("%s: HTTP %d, want 207 or an explicit cross-version conversion refusal", label, resp.Status)
		return nil
	}
	strictCardConversionVerifyReport(t, label, response, fixture, target)
	return nil
}

func strictRunCardConversion(ctx context.Context, t *harness.T) error {
	addressbook, err := strictCardReportCreateAddressbook(ctx, t, "strict-carddav-conversion")
	if err != nil {
		return err
	}
	versions, err := strictNonstandardAddressDataVersions(ctx, t, addressbook)
	if err != nil {
		return err
	}
	for _, source := range versions {
		uid := fmt.Sprintf("urn:caldavtest:conversion:%x", t.Fixtures.RNG().Uint64())
		fixture := &strictCardConversionFixture{
			Version: source, UID: uid, Body: strictCardConversionBody(source, uid),
			Path: fixtures.JoinPath(addressbook, "conversion-"+strings.ReplaceAll(source, ".", "")+".vcf"),
		}
		created, err := strictCardConversionCreate(ctx, t, fixture)
		if err != nil {
			return err
		}
		if !created {
			continue
		}
		for _, target := range versions {
			if err := strictCardConversionGET(ctx, t, fixture, target); err != nil {
				return err
			}
			for _, report := range []string{"addressbook-query", "addressbook-multiget"} {
				if err := strictCardConversionReport(ctx, t, addressbook, fixture, target, report); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func registerStrictCardConversion(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-carddav-conversion",
		Cases: []harness.Case{
			{
				ID: "19e.3a-carddav-address-data-conversion", Group: "strict-carddav-conversion", Kind: harness.Positive,
				Requires: []string{"addressbook"}, RequiresFunc: abRequired,
				Run: strictRunCardConversion,
			},
		},
	})
}
