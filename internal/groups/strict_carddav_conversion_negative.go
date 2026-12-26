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
)

const strictCardXCardNamespace = "urn:ietf:params:xml:ns:vcard-4.0"

type strictCardDataFormat struct {
	MediaType string
	Version   string
}

type strictCardUnadvertisedCandidate struct {
	Format      strictCardDataFormat
	ContentType string
	Extension   string
	Body        []byte
}

func strictCardDataFormatKey(mediaType, version string) string {
	return strings.ToLower(mediaType) + "\x00" + version
}

func strictCardDataFormats(ctx context.Context, t *harness.T, addressbook string) ([]strictCardDataFormat, error) {
	response, err := strictReportPropfind(ctx, t, addressbook, false, `<C:supported-address-data xmlns:C="urn:ietf:params:xml:ns:carddav"/>`)
	if err != nil {
		return nil, err
	}
	property := strictXMLProperty(response, carddavNamespace, "supported-address-data", 200)
	if property == nil {
		if strictXMLProperty(response, carddavNamespace, "supported-address-data", 404) != nil {
			return []strictCardDataFormat{{MediaType: "text/vcard", Version: "3.0"}}, nil
		}
		return nil, fmt.Errorf("supported-address-data propstat missing")
	}
	seen := map[string]bool{}
	var formats []strictCardDataFormat
	for _, dataType := range strictXMLChildren(property, carddavNamespace, "address-data-type") {
		contentType := strictXMLAttr(dataType, "", "content-type")
		if contentType == "" {
			contentType = "text/vcard"
		}
		mediaType, parameters, err := mime.ParseMediaType(contentType)
		if err != nil {
			return nil, fmt.Errorf("supported-address-data content-type %q: %w", contentType, err)
		}
		version := strictXMLAttr(dataType, "", "version")
		if version == "" {
			version = parameters["version"]
		}
		if version == "" {
			version = "3.0"
		}
		key := strictCardDataFormatKey(mediaType, version)
		if seen[key] {
			continue
		}
		seen[key] = true
		formats = append(formats, strictCardDataFormat{MediaType: strings.ToLower(mediaType), Version: version})
	}
	if len(formats) == 0 {
		return nil, fmt.Errorf("supported-address-data contains no address-data-type")
	}
	return formats, nil
}

func strictCardConversionVersions(formats []strictCardDataFormat) []string {
	advertised := map[string]bool{}
	for _, format := range formats {
		if format.MediaType == "text/vcard" && (format.Version == "3.0" || format.Version == "4.0") {
			advertised[format.Version] = true
		}
	}
	var versions []string
	for _, version := range []string{"3.0", "4.0"} {
		if advertised[version] {
			versions = append(versions, version)
		}
	}
	return versions
}

func strictCardConversionXCardBody(uid string) []byte {
	return []byte(`<?xml version="1.0" encoding="UTF-8"?><vcards xmlns="` + strictCardXCardNamespace + `"><vcard><uid><uri>` + xmlEsc(uid) + `</uri></uid><fn><text>Unadvertised Format</text></fn><n><surname>Format</surname><given>Unadvertised</given><additional/><prefix/><suffix/></n></vcard></vcards>`)
}

func strictCardUnadvertisedCandidates(uid string) []strictCardUnadvertisedCandidate {
	return []strictCardUnadvertisedCandidate{
		{Format: strictCardDataFormat{MediaType: "text/vcard", Version: "3.0"}, ContentType: strictExtensionVCard3MediaType, Extension: "vcf", Body: strictCardConversionBody("3.0", uid)},
		{Format: strictCardDataFormat{MediaType: "text/vcard", Version: "4.0"}, ContentType: strictExtensionVCard4MediaType, Extension: "vcf", Body: strictCardConversionBody("4.0", uid)},
		{Format: strictCardDataFormat{MediaType: "application/vcard+xml", Version: "4.0"}, ContentType: "application/vcard+xml; charset=utf-8", Extension: "xml", Body: strictCardConversionXCardBody(uid)},
	}
}

func strictCardSelectUnadvertised(formats []strictCardDataFormat, uid string) *strictCardUnadvertisedCandidate {
	advertised := map[string]bool{}
	for _, format := range formats {
		advertised[strictCardDataFormatKey(format.MediaType, format.Version)] = true
	}
	for _, candidate := range strictCardUnadvertisedCandidates(uid) {
		unadvertised := !advertised[strictCardDataFormatKey(candidate.Format.MediaType, candidate.Format.Version)]
		if candidate.Format.MediaType == "application/vcard+xml" {
			unadvertised = true
			for _, format := range formats {
				if format.MediaType == candidate.Format.MediaType {
					unadvertised = false
					break
				}
			}
		}
		if unadvertised {
			return &candidate
		}
	}
	return nil
}

func strictCardConversionDataLeak(node *strictXMLNode) bool {
	if node == nil {
		return false
	}
	if node.Name.Space == carddavNamespace && node.Name.Local == "address-data" || node.Name.Local == "vcard" || node.Name.Local == "vcards" {
		return true
	}
	for _, child := range node.Children {
		if strictCardConversionDataLeak(child) {
			return true
		}
	}
	return false
}

func strictCardConversionRequireTopLevelPrecondition(t *harness.T, label string, resp *client.Response, local string) bool {
	valid := true
	if resp.Status < 400 || resp.Status >= 600 {
		t.Errorf("%s: HTTP %d, want a 4xx/5xx precondition failure", label, resp.Status)
		valid = false
	}
	root, err := strictParseXML(resp.Body)
	if err != nil {
		t.Errorf("%s: malformed precondition response: %v", label, err)
		return false
	}
	if root == nil || root.Name.Space != davNamespace || root.Name.Local != "error" {
		t.Errorf("%s: response root is not DAV:error", label)
		valid = false
	} else {
		if strictXMLFirst(root, carddavNamespace, local) == nil {
			t.Errorf("%s: DAV:error missing direct child CARDDAV:%s", label, local)
			valid = false
		}
		if strictXMLDescendant(root, davNamespace, "response") != nil {
			t.Errorf("%s: top-level rejection contained DAV:response", label)
			valid = false
		}
	}
	if strictCardConversionDataLeak(root) {
		t.Errorf("%s: rejection returned address data", label)
		valid = false
	}
	if valid {
		t.Notef("%s: verified top-level CARDDAV:%s", label, local)
	}
	return valid
}

func strictCardConversionRequireHrefPrecondition(t *harness.T, label string, response *strictXMLNode, local string) bool {
	valid := true
	status := strictXMLText(strictXMLFirst(response, davNamespace, "status"))
	code, err := dav.StatusCode(status)
	if err != nil || code < 400 || code >= 600 {
		t.Errorf("%s: per-href status = %q, want a 4xx/5xx status", label, status)
		valid = false
	} else {
		t.Notef("%s: recorded per-href HTTP %d", label, code)
	}
	errorNode := strictXMLFirst(response, davNamespace, "error")
	if errorNode == nil || strictXMLFirst(errorNode, carddavNamespace, local) == nil {
		t.Errorf("%s: per-href DAV:error missing direct child CARDDAV:%s", label, local)
		valid = false
	}
	if strictCardConversionDataLeak(response) {
		t.Errorf("%s: per-href rejection returned address data", label)
		valid = false
	}
	if valid {
		t.Notef("%s: verified per-href CARDDAV:%s", label, local)
	}
	return valid
}

func strictCardConversionNegativeGET(ctx context.Context, t *harness.T, fixture *strictCardConversionFixture, target string) error {
	accept := strictExtensionVCard3MediaType
	if target == "4.0" {
		accept = strictExtensionVCard4MediaType
	}
	resp, err := t.Fixtures.Request(ctx, "GET", fixture.Path, nil, map[string]string{"Accept": accept})
	if err != nil {
		return err
	}
	label := "CardDAV negative conversion GET " + fixture.Version + " to " + target
	strictNoteStatus(t, label, resp)
	if resp.Status == 200 {
		strictCardConversionMediaType(t, label, resp.Headers.Get("Content-Type"), target)
		strictCardConversionVerify(t, label, resp.Body, target, fixture.UID)
		t.Notef("%s: conversion succeeded; refusal variant not applicable", label)
		return nil
	}
	strictCardConversionRequireTopLevelPrecondition(t, label, resp, "supported-address-data-conversion")
	return nil
}

func strictCardConversionNegativeReport(ctx context.Context, t *harness.T, addressbook string, fixture *strictCardConversionFixture, target, report string) error {
	depth := "1"
	if report == "addressbook-multiget" {
		depth = "0"
	}
	body := strictNonstandardCardReportBody(report, "", fixture.Path, fixture.UID, target)
	resp, err := t.Fixtures.Request(ctx, "REPORT", addressbook, body, map[string]string{"Depth": depth})
	if err != nil {
		return err
	}
	label := "CardDAV negative conversion " + report + " " + fixture.Version + " to " + target
	strictNoteStatus(t, label, resp)
	if resp.Status != 207 {
		strictCardConversionRequireTopLevelPrecondition(t, label, resp, "supported-address-data-conversion")
		return nil
	}
	response := strictCardConversionReportResponse(t, label, resp.Body, fixture.Path)
	if response == nil {
		return nil
	}
	status := strictXMLText(strictXMLFirst(response, davNamespace, "status"))
	code, statusErr := dav.StatusCode(status)
	if strictXMLFirst(response, davNamespace, "error") != nil || statusErr == nil && code >= 400 {
		strictCardConversionRequireHrefPrecondition(t, label, response, "supported-address-data-conversion")
		return nil
	}
	strictCardConversionVerifyReport(t, label, response, fixture, target)
	t.Notef("%s: conversion succeeded; refusal variant not applicable", label)
	return nil
}

func strictCardConversionFormatReportBody(report string, format strictCardDataFormat, path, uid string) []byte {
	property := `<D:prop><D:getetag/><C:address-data content-type="` + xmlEsc(format.MediaType) + `" version="` + xmlEsc(format.Version) + `"/></D:prop>`
	if report == "addressbook-multiget" {
		return []byte(`<?xml version="1.0" encoding="utf-8"?><C:addressbook-multiget xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:carddav">` + property + `<D:href>` + xmlEsc("/"+path) + `</D:href></C:addressbook-multiget>`)
	}
	filter := `<C:filter><C:prop-filter name="UID"><C:text-match>` + xmlEsc(uid) + `</C:text-match></C:prop-filter></C:filter>`
	return []byte(`<?xml version="1.0" encoding="utf-8"?><C:addressbook-query xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:carddav">` + property + filter + `</C:addressbook-query>`)
}

func strictCardConversionUnadvertisedReport(ctx context.Context, t *harness.T, addressbook string, fixture *strictCardConversionFixture, candidate *strictCardUnadvertisedCandidate, report string) error {
	depth := "1"
	if report == "addressbook-multiget" {
		depth = "0"
	}
	body := strictCardConversionFormatReportBody(report, candidate.Format, fixture.Path, fixture.UID)
	resp, err := t.Fixtures.Request(ctx, "REPORT", addressbook, body, map[string]string{"Depth": depth})
	if err != nil {
		return err
	}
	label := "CardDAV unadvertised " + candidate.Format.MediaType + " " + candidate.Format.Version + " " + report
	strictNoteStatus(t, label, resp)
	strictCardConversionRequireTopLevelPrecondition(t, label, resp, "supported-address-data")
	return nil
}

func strictCardConversionUnadvertisedPUT(ctx context.Context, t *harness.T, addressbook string, candidate *strictCardUnadvertisedCandidate) error {
	path := fixtures.JoinPath(addressbook, "unadvertised-format."+candidate.Extension)
	t.Fixtures.Track(path)
	resp, err := t.Fixtures.Request(ctx, "PUT", path, candidate.Body, map[string]string{"Content-Type": candidate.ContentType})
	if err != nil {
		return err
	}
	label := "CardDAV unadvertised storage " + candidate.Format.MediaType + " " + candidate.Format.Version
	strictNoteStatus(t, label, resp)
	if resp.Status >= 200 && resp.Status < 300 {
		t.Errorf("%s: HTTP %d accepted an unadvertised input format", label, resp.Status)
	} else {
		strictCardConversionRequireTopLevelPrecondition(t, label, resp, "supported-address-data")
	}
	check, err := t.Fixtures.Request(ctx, "GET", path, nil, nil)
	if err != nil {
		return err
	}
	strictNoteStatus(t, label+" post-rejection GET", check)
	if check.Status != 404 {
		t.Errorf("%s: post-rejection GET returned HTTP %d, want 404; rejected object may have been stored", label, check.Status)
	}
	return nil
}

func strictRunCardConversionNegative(ctx context.Context, t *harness.T) error {
	addressbook, err := strictCardReportCreateAddressbook(ctx, t, "strict-carddav-conversion-negative")
	if err != nil {
		return err
	}
	formats, err := strictCardDataFormats(ctx, t, addressbook)
	if err != nil {
		return err
	}
	versions := strictCardConversionVersions(formats)
	var created []*strictCardConversionFixture
	for _, source := range versions {
		uid := fmt.Sprintf("urn:caldavtest:conversion-negative:%x", t.Fixtures.RNG().Uint64())
		fixture := &strictCardConversionFixture{
			Version: source, UID: uid, Body: strictCardConversionBody(source, uid),
			Path: fixtures.JoinPath(addressbook, "negative-"+strings.ReplaceAll(source, ".", "")+".vcf"),
		}
		ok, err := strictCardConversionCreate(ctx, t, fixture)
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		created = append(created, fixture)
		if err := strictCardConversionGET(ctx, t, fixture, source); err != nil {
			return err
		}
		for _, report := range []string{"addressbook-query", "addressbook-multiget"} {
			if err := strictCardConversionReport(ctx, t, addressbook, fixture, source, report); err != nil {
				return err
			}
		}
		for _, target := range versions {
			if target == source {
				continue
			}
			if err := strictCardConversionNegativeGET(ctx, t, fixture, target); err != nil {
				return err
			}
			for _, report := range []string{"addressbook-query", "addressbook-multiget"} {
				if err := strictCardConversionNegativeReport(ctx, t, addressbook, fixture, target, report); err != nil {
					return err
				}
			}
		}
	}
	if len(versions) < 2 {
		t.Notef("CardDAV negative conversion: fewer than two vCard versions advertised; cross-version refusal variant not applicable")
	}
	candidate := strictCardSelectUnadvertised(formats, fmt.Sprintf("urn:caldavtest:unadvertised:%x", t.Fixtures.RNG().Uint64()))
	if candidate == nil {
		t.Notef("CardDAV unadvertised format: all supported fixture formats are advertised; negative variant not applicable")
		return nil
	}
	if err := strictCardConversionUnadvertisedPUT(ctx, t, addressbook, candidate); err != nil {
		return err
	}
	if len(created) == 0 {
		t.Notef("CardDAV unadvertised REPORT: no advertised vCard source fixture available; variant not applicable")
		return nil
	}
	for _, report := range []string{"addressbook-query", "addressbook-multiget"} {
		if err := strictCardConversionUnadvertisedReport(ctx, t, addressbook, created[0], candidate, report); err != nil {
			return err
		}
	}
	return nil
}

func registerStrictCardConversionNegative(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-carddav-conversion-negative",
		Cases: []harness.Case{
			{
				ID: "19e.4-carddav-conversion-rejection", Group: "strict-carddav-conversion-negative", Kind: harness.Negative,
				Requires: []string{"addressbook"}, RequiresFunc: abRequired,
				Run: strictRunCardConversionNegative,
			},
		},
	})
}
