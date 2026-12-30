package groups

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

const strictCardAdditionalCaseID = "19e.3b-carddav-additional-address-data-formats"

type strictCardAdditionalFixture struct {
	Format      strictCardDataFormat
	UID         string
	Path        string
	Body        []byte
	ContentType string
}

func strictCardAdditionalKey(format strictCardDataFormat) string {
	return format.MediaType + " " + format.Version
}

func strictCardAdditionalText(format strictCardDataFormat) bool {
	return format.MediaType == "text/vcard" && (format.Version == "3.0" || format.Version == "4.0")
}

func strictCardAdditionalKnown(format strictCardDataFormat) bool {
	return strictCardAdditionalText(format) || format.MediaType == strictXCardConversionMediaType && format.Version == "4.0"
}

func strictCardAdditionalXCardBody(uid string) []byte {
	return []byte(`<?xml version="1.0" encoding="UTF-8"?><vcards xmlns="` + strictCardXCardNamespace + `"><vcard>` +
		`<uid><uri>` + xmlEsc(uid) + `</uri></uid>` +
		`<fn><text>Conversion Alias</text></fn>` +
		`<n><surname>Conversion</surname><given>Alias</given><additional></additional><prefix></prefix><suffix></suffix></n>` +
		`<email><parameters><type><text>work</text></type></parameters><text>conversion@example.com</text></email>` +
		`<x-caldavtest-conversion><parameters><x-caldavtest-meta><unknown>metadata</unknown></x-caldavtest-meta></parameters><unknown>conversion-value</unknown></x-caldavtest-conversion>` +
		`<group name="item1"><x-caldavtest-grouped><parameters><type><text>home</text></type></parameters><unknown>group-value</unknown></x-caldavtest-grouped></group>` +
		`</vcard></vcards>`)
}

func strictCardAdditionalContentType(format strictCardDataFormat) string {
	if format.MediaType == strictXCardConversionMediaType {
		return strictXCardConversionMediaType + "; version=" + format.Version + "; charset=utf-8"
	}
	if format.Version == "4.0" {
		return strictExtensionVCard4MediaType
	}
	return strictExtensionVCard3MediaType
}

func strictCardAdditionalSource(addressbook string, format strictCardDataFormat, uid string) *strictCardAdditionalFixture {
	if !strictCardAdditionalKnown(format) {
		return nil
	}
	body := strictCardAdditionalXCardBody(uid)
	extension := "xml"
	if strictCardAdditionalText(format) {
		body = strictCardConversionBody(format.Version, uid)
		extension = "vcf"
	}
	name := strings.NewReplacer(".", "", "/", "-", "+", "-", " ", "-").Replace(strictCardAdditionalKey(format))
	return &strictCardAdditionalFixture{
		Format: format, UID: uid, Body: body, ContentType: strictCardAdditionalContentType(format),
		Path: fixtures.JoinPath(addressbook, "additional-"+name+"."+extension),
	}
}

func strictCardAdditionalVerifyText(t *harness.T, label string, body []byte, format strictCardDataFormat, uid string) bool {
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
	valid := true
	if begins != 1 || ends != 1 {
		t.Errorf("%s: VCARD BEGIN/END counts = %d/%d, want 1/1", label, begins, ends)
		valid = false
	}
	return strictExtensionExpectProperties(t, label, body, strictCardConversionProperties(format.Version, uid), true) && valid
}

func strictCardAdditionalVerifyXCard(t *harness.T, label string, body []byte, uid string) bool {
	actual, err := strictParseXML(body)
	if err != nil {
		t.Errorf("%s: malformed xCard XML: %v", label, err)
		return false
	}
	expected, err := strictParseXML(strictCardAdditionalXCardBody(uid))
	if err != nil {
		t.Errorf("%s: malformed reference xCard: %v", label, err)
		return false
	}
	if strictXCardValueCanonical(actual) != strictXCardValueCanonical(expected) {
		t.Errorf("%s: xCard differs from the equivalent address-data semantics", label)
		return false
	}
	return true
}

func strictCardAdditionalVerify(t *harness.T, label string, body []byte, format strictCardDataFormat, uid string) bool {
	if format.MediaType == strictXCardConversionMediaType {
		return strictCardAdditionalVerifyXCard(t, label, body, uid)
	}
	return strictCardAdditionalVerifyText(t, label, body, format, uid)
}

func strictCardAdditionalGETMetadata(t *harness.T, label, contentType string, format strictCardDataFormat) bool {
	if format.MediaType == strictXCardConversionMediaType {
		return strictXCardConversionExpectMediaType(t, label, contentType)
	}
	return strictCardConversionMediaType(t, label, contentType, format.Version)
}

func strictCardAdditionalDataMetadata(t *harness.T, label string, data *strictXMLNode, format strictCardDataFormat) bool {
	if format.MediaType == strictXCardConversionMediaType {
		return strictXCardConversionDataMediaType(t, label, data)
	}
	return strictCardConversionDataMediaType(t, label, data, format.Version)
}

func strictCardAdditionalCreate(ctx context.Context, t *harness.T, fixture *strictCardAdditionalFixture) error {
	t.Fixtures.Track(fixture.Path)
	response, err := t.Fixtures.Request(ctx, "PUT", fixture.Path, fixture.Body, map[string]string{"Content-Type": fixture.ContentType})
	if err != nil {
		return err
	}
	label := "19e.3b " + strictCardAdditionalKey(fixture.Format) + " advertised storage"
	strictNoteStatus(t, label, response)
	if response.Status != 200 && response.Status != 201 && response.Status != 204 {
		t.Errorf("%s: HTTP %d, want 200/201/204", label, response.Status)
		return fmt.Errorf("%s returned HTTP %d", label, response.Status)
	}
	return nil
}

func strictCardAdditionalGET(ctx context.Context, t *harness.T, source *strictCardAdditionalFixture, target strictCardDataFormat) error {
	response, err := t.Fixtures.Request(ctx, "GET", source.Path, nil, map[string]string{"Accept": strictCardAdditionalContentType(target)})
	if err != nil {
		return err
	}
	label := "19e.3b GET " + strictCardAdditionalKey(source.Format) + " to " + strictCardAdditionalKey(target)
	strictNoteStatus(t, label, response)
	if strictCardConversionRefusal(t, label, response, nil, strictCardAdditionalKey(source.Format), strictCardAdditionalKey(target)) {
		return nil
	}
	if response.Status != 200 {
		t.Errorf("%s: HTTP %d, want 200 or an explicit cross-format refusal", label, response.Status)
		return fmt.Errorf("%s returned HTTP %d", label, response.Status)
	}
	valid := strictCardAdditionalGETMetadata(t, label, response.Headers.Get("Content-Type"), target)
	valid = strictCardAdditionalVerify(t, label, response.Body, target, source.UID) && valid
	if !valid {
		return fmt.Errorf("%s returned invalid address data", label)
	}
	return nil
}

func strictCardAdditionalReportBody(report string, format strictCardDataFormat, path, uid string) []byte {
	property := `<D:prop><D:getetag/><C:address-data content-type="` + xmlEsc(format.MediaType) + `" version="` + xmlEsc(format.Version) + `"/></D:prop>`
	if report == "addressbook-multiget" {
		return []byte(`<?xml version="1.0" encoding="utf-8"?><C:addressbook-multiget xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:carddav">` + property + `<D:href>` + xmlEsc(path) + `</D:href></C:addressbook-multiget>`)
	}
	filter := `<C:filter><C:prop-filter name="UID"><C:text-match>` + xmlEsc(uid) + `</C:text-match></C:prop-filter></C:filter>`
	return []byte(`<?xml version="1.0" encoding="utf-8"?><C:addressbook-query xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:carddav">` + property + filter + `</C:addressbook-query>`)
}

func strictCardAdditionalResolveHREF(cl *client.Client, response *client.Response, raw string) (string, error) {
	if response == nil || response.URL == nil {
		return "", fmt.Errorf("REPORT response URL is unavailable")
	}
	reference, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", fmt.Errorf("invalid REPORT href: %w", err)
	}
	base := *response.URL
	base.Path = strings.TrimSuffix(base.Path, "/") + "/"
	base.RawPath = ""
	resolved := base.ResolveReference(reference)
	root, err := url.Parse(cl.Root())
	if err != nil {
		return "", err
	}
	if resolved.Scheme != "http" && resolved.Scheme != "https" || resolved.Host == "" || resolved.User != nil || resolved.RawQuery != "" || resolved.Fragment != "" {
		return "", fmt.Errorf("unsafe REPORT href %q", raw)
	}
	if !strictParentSameOrigin(resolved, root) {
		return "", fmt.Errorf("cross-origin REPORT href %q was not dereferenced: %w", raw, fixtures.ErrUnsupported)
	}
	if resolved.Path == "" {
		return "", fmt.Errorf("empty REPORT href path")
	}
	return resolved.EscapedPath(), nil
}

func strictCardAdditionalReportResponse(cl *client.Client, response *client.Response, path string) (*strictXMLNode, error) {
	root, err := strictParseXML(response.Body)
	if err != nil {
		return nil, fmt.Errorf("malformed REPORT response: %w", err)
	}
	if root == nil || root.Name.Space != davNamespace || root.Name.Local != "multistatus" {
		return nil, fmt.Errorf("REPORT response root is not DAV:multistatus")
	}
	responses := strictXMLChildren(root, davNamespace, "response")
	if len(responses) != 1 {
		return nil, fmt.Errorf("REPORT response count = %d, want exactly one", len(responses))
	}
	target := responses[0]
	hrefs := strictXMLChildren(target, davNamespace, "href")
	if len(hrefs) != 1 || strings.TrimSpace(strictXMLText(hrefs[0])) == "" {
		return nil, fmt.Errorf("REPORT target requires one nonempty DAV:href")
	}
	resolved, err := strictCardAdditionalResolveHREF(cl, response, strictXMLText(hrefs[0]))
	if err != nil {
		return nil, err
	}
	if strictPrincipalMatchPath(resolved) != strictPrincipalMatchPath(path) {
		return nil, fmt.Errorf("REPORT response href %q does not match %q", resolved, path)
	}
	return target, nil
}

func strictCardAdditionalVerifyReport(t *harness.T, label string, response *strictXMLNode, source *strictCardAdditionalFixture, target strictCardDataFormat) bool {
	if response == nil {
		return false
	}
	valid := true
	if status := strictXMLText(strictXMLFirst(response, davNamespace, "status")); status != "" {
		code, err := dav.StatusCode(status)
		if err != nil || code < 200 || code >= 300 {
			t.Errorf("%s: response status = %q, want 2xx", label, status)
			valid = false
		}
	}
	if strictXMLFirst(response, davNamespace, "error") != nil {
		t.Errorf("%s: successful response contains DAV:error", label)
		valid = false
	}
	nodes := strictCardReportDataNodes(response)
	data := strictXMLProperty(response, carddavNamespace, "address-data", 200)
	if len(nodes) != 1 || data == nil {
		t.Errorf("%s: address-data count = %d with 200 propstat %v, want exactly one", label, len(nodes), data != nil)
		return false
	}
	if len(data.Children) != 0 {
		t.Errorf("%s: address-data contains child elements instead of PCDATA", label)
		valid = false
	}
	valid = strictCardAdditionalDataMetadata(t, label, data, target) && valid
	payload := []byte(strictXMLText(data))
	if target.MediaType == strictXCardConversionMediaType {
		payload = []byte(strings.TrimSpace(strictXMLText(data)))
	}
	valid = strictCardAdditionalVerify(t, label, payload, target, source.UID) && valid
	return valid
}

func strictCardAdditionalREPORT(ctx context.Context, t *harness.T, addressbook string, source *strictCardAdditionalFixture, target strictCardDataFormat, report string) error {
	depth := "1"
	if report == "addressbook-multiget" {
		depth = "0"
	}
	response, err := t.Fixtures.Request(ctx, "REPORT", addressbook, strictCardAdditionalReportBody(report, target, source.Path, source.UID), map[string]string{"Depth": depth, "Accept": strictCardAdditionalContentType(target), "Content-Type": "application/xml; charset=utf-8"})
	if err != nil {
		return err
	}
	label := "19e.3b " + report + " " + strictCardAdditionalKey(source.Format) + " to " + strictCardAdditionalKey(target)
	strictNoteStatus(t, label, response)
	var targetResponse *strictXMLNode
	if response.Status == 207 {
		targetResponse, err = strictCardAdditionalReportResponse(t.Client, response, source.Path)
		if err != nil {
			if !errors.Is(err, fixtures.ErrUnsupported) {
				t.Errorf("%s: %v", label, err)
			}
			return err
		}
	}
	if strictCardConversionRefusal(t, label, response, targetResponse, strictCardAdditionalKey(source.Format), strictCardAdditionalKey(target)) {
		return nil
	}
	if response.Status != 207 {
		t.Errorf("%s: HTTP %d, want 207 or an explicit cross-format refusal", label, response.Status)
		return fmt.Errorf("%s returned HTTP %d", label, response.Status)
	}
	if !strictCardAdditionalVerifyReport(t, label, targetResponse, source, target) {
		return fmt.Errorf("%s returned invalid address data", label)
	}
	return nil
}

func strictCardAdditionalPair(ctx context.Context, t *harness.T, addressbook string, source *strictCardAdditionalFixture, target strictCardDataFormat) error {
	if err := strictCardAdditionalGET(ctx, t, source, target); err != nil {
		return err
	}
	for _, report := range []string{"addressbook-query", "addressbook-multiget"} {
		if err := strictCardAdditionalREPORT(ctx, t, addressbook, source, target, report); err != nil {
			return err
		}
	}
	return nil
}

func strictCardAdditionalRun(ctx context.Context, t *harness.T) error {
	addressbook, err := strictCardReportCreateAddressbook(ctx, t, "strict-carddav-additional-formats")
	if err != nil {
		return err
	}
	formats, err := strictCardDataFormats(ctx, t, addressbook)
	if err != nil {
		return err
	}
	knownAdditional := false
	for _, format := range formats {
		if strictCardAdditionalKnown(format) && !strictCardAdditionalText(format) {
			knownAdditional = true
		}
		if !strictCardAdditionalKnown(format) {
			t.Notef("19e.3b %s has no format-specific valid fixture and semantic comparator; format skipped", strictCardAdditionalKey(format))
		}
	}
	if !knownAdditional {
		return fmt.Errorf("19e.3b no additional advertised format has a valid fixture and semantic comparator: %w", fixtures.ErrUnsupported)
	}
	sources := map[string]*strictCardAdditionalFixture{}
	for _, format := range formats {
		if !strictCardAdditionalKnown(format) {
			continue
		}
		uid := fmt.Sprintf("urn:caldavtest:additional:%s:%x", strictCardAdditionalKey(format), t.Fixtures.RNG().Uint64())
		fixture := strictCardAdditionalSource(addressbook, format, uid)
		if err := strictCardAdditionalCreate(ctx, t, fixture); err != nil {
			return err
		}
		sources[strictCardDataFormatKey(format.MediaType, format.Version)] = fixture
	}
	ran := 0
	reduced := 0
	covered := 0
	for _, sourceFormat := range formats {
		for _, targetFormat := range formats {
			if !strictCardAdditionalKnown(sourceFormat) || !strictCardAdditionalKnown(targetFormat) {
				reduced++
				continue
			}
			if strictCardAdditionalText(sourceFormat) && strictCardAdditionalText(targetFormat) {
				covered++
				continue
			}
			source := sources[strictCardDataFormatKey(sourceFormat.MediaType, sourceFormat.Version)]
			err := strictCardAdditionalPair(ctx, t, addressbook, source, targetFormat)
			if errors.Is(err, fixtures.ErrUnsupported) {
				t.Notef("19e.3b %s to %s reduced: %v", strictCardAdditionalKey(sourceFormat), strictCardAdditionalKey(targetFormat), err)
				reduced++
				continue
			}
			if err != nil {
				return err
			}
			ran++
		}
	}
	t.Notef("19e.3b additional format matrix ran %d pairs, reduced %d pairs, and left %d text/vCard pairs to 19e.3a", ran, reduced, covered)
	if ran == 0 {
		return fmt.Errorf("19e.3b no additional format pair could be verified: %w", fixtures.ErrUnsupported)
	}
	return nil
}

func registerStrictCardAdditionalFormats(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-carddav-additional-formats",
		Cases: []harness.Case{{
			ID: strictCardAdditionalCaseID, Group: "strict-carddav-additional-formats", Kind: harness.Positive,
			Requires: []string{"addressbook"}, RequiresFunc: abRequired,
			Run: strictCardAdditionalRun,
		}},
	})
}
