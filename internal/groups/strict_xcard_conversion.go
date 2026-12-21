package groups

import (
	"context"
	"encoding/xml"
	"fmt"
	"mime"
	"reflect"
	"sort"
	"strings"

	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

const strictXCardConversionMediaType = "application/vcard+xml"

func strictXCardConversionSource(uid string) []byte {
	lines := []string{
		"BEGIN:VCARD",
		"VERSION:4.0",
		"UID:" + uid,
		"FN:Structured Contact",
		"N;SORT-AS=Contact,Structured:Contact;Structured;;;",
		"ORG:ABC\\, Inc.;North American Division;Marketing",
		"GENDER:O;it's complicated",
		"CLIENTPIDMAP:1;urn:uuid:3df403f4-5924-4bb7-b077-3c711d9eb34b",
		"ADR;LABEL=\"123 Main St\\nAny Town, Suite\";PREF=1:;;123 Main St,Suite;Any Town;CA;91921-1234;U.S.A.",
		"CATEGORIES;TYPE=work,home;PID=1.1,1.2:Meetings,Work",
		"PHOTO;TYPE=work;MEDIATYPE=image/png;PREF=1:https://example.test/photo.png",
		"REV:20260102T030405Z",
		"TZ;VALUE=utc-offset:-0500",
		"LANG;PREF=1:fr-ca",
		"X-CALDAVTEST-BOOLEAN;VALUE=boolean:true",
		"X-CALDAVTEST-INTEGER;VALUE=integer:10",
		"X-CALDAVTEST-FLOAT;VALUE=float:-0.0",
		"X-CALDAVTEST-COFFEE;X-CALDAVTEST-META=Metadata:Stenophylla;Guinea\\,Africa",
		"item1.EMAIL;TYPE=work:contact@example.test",
		`XML:<a xmlns="http://www.w3.org/1999/xhtml" href="https://example.test/">My web page!</a>`,
		"END:VCARD",
	}
	return []byte(strings.Join(lines, "\r\n") + "\r\n")
}

func strictXCardConversionExpected(uid string) []byte {
	return []byte(`<?xml version="1.0" encoding="UTF-8"?><vcards xmlns="` + strictCardXCardNamespace + `"><vcard>` +
		`<uid><uri>` + xmlEsc(uid) + `</uri></uid>` +
		`<fn><text>Structured Contact</text></fn>` +
		`<n><parameters><sort-as><text>Contact</text><text>Structured</text></sort-as></parameters><surname>Contact</surname><given>Structured</given><additional></additional><prefix></prefix><suffix></suffix></n>` +
		`<org><text>ABC, Inc.</text><text>North American Division</text><text>Marketing</text></org>` +
		`<gender><sex>O</sex><identity>it's complicated</identity></gender>` +
		`<clientpidmap><sourceid>1</sourceid><uri>urn:uuid:3df403f4-5924-4bb7-b077-3c711d9eb34b</uri></clientpidmap>` +
		"<adr><parameters><label><text>123 Main St\nAny Town, Suite</text></label><pref><integer>1</integer></pref></parameters><pobox></pobox><ext></ext><street>123 Main St</street><street>Suite</street><locality>Any Town</locality><region>CA</region><code>91921-1234</code><country>U.S.A.</country></adr>" +
		`<categories><parameters><pid><text>1.1</text><text>1.2</text></pid><type><text>work</text><text>home</text></type></parameters><text>Meetings</text><text>Work</text></categories>` +
		`<photo><parameters><mediatype><text>image/png</text></mediatype><pref><integer>1</integer></pref><type><text>work</text></type></parameters><uri>https://example.test/photo.png</uri></photo>` +
		`<rev><timestamp>20260102T030405Z</timestamp></rev>` +
		`<tz><utc-offset>-0500</utc-offset></tz>` +
		`<lang><parameters><pref><integer>1</integer></pref></parameters><language-tag>fr-ca</language-tag></lang>` +
		`<x-caldavtest-boolean><boolean>true</boolean></x-caldavtest-boolean>` +
		`<x-caldavtest-integer><integer>10</integer></x-caldavtest-integer>` +
		`<x-caldavtest-float><float>-0.0</float></x-caldavtest-float>` +
		`<x-caldavtest-coffee><parameters><x-caldavtest-meta><unknown>Metadata</unknown></x-caldavtest-meta></parameters><unknown>Stenophylla;Guinea,Africa</unknown></x-caldavtest-coffee>` +
		`<group name="item1"><email><parameters><type><text>work</text></type></parameters><text>contact@example.test</text></email></group>` +
		`<a xmlns="http://www.w3.org/1999/xhtml" href="https://example.test/">My web page!</a>` +
		`</vcard></vcards>`)
}

func strictXCardConversionCanonical(node *strictXMLNode) string {
	var builder strings.Builder
	fmt.Fprintf(&builder, "<%q %q", node.Name.Space, node.Name.Local)
	attributes := append([]xml.Attr(nil), node.Attr...)
	sort.Slice(attributes, func(i, j int) bool {
		if attributes[i].Name.Space != attributes[j].Name.Space {
			return attributes[i].Name.Space < attributes[j].Name.Space
		}
		if attributes[i].Name.Local != attributes[j].Name.Local {
			return attributes[i].Name.Local < attributes[j].Name.Local
		}
		return attributes[i].Value < attributes[j].Value
	})
	for _, attribute := range attributes {
		if attribute.Name.Space == "xmlns" || attribute.Name.Space == "" && attribute.Name.Local == "xmlns" {
			continue
		}
		fmt.Fprintf(&builder, " %q %q=%q", attribute.Name.Space, attribute.Name.Local, attribute.Value)
	}
	builder.WriteString(">")
	if strings.TrimSpace(node.Text) != "" {
		fmt.Fprintf(&builder, "%q", node.Text)
	}
	children := make([]string, 0, len(node.Children))
	for _, child := range node.Children {
		children = append(children, strictXCardConversionCanonical(child))
	}
	if node.Name.Space == strictCardXCardNamespace {
		switch node.Name.Local {
		case "vcard", "group", "parameters", "type":
			sort.Strings(children)
		}
	}
	for _, child := range children {
		builder.WriteString(child)
	}
	builder.WriteString(">")
	return builder.String()
}

func strictXCardConversionVerify(t *harness.T, label string, body []byte, uid string) bool {
	actual, err := strictParseXML(body)
	if err != nil {
		t.Errorf("%s: malformed xCard XML: %v", label, err)
		return false
	}
	expected, err := strictParseXML(strictXCardConversionExpected(uid))
	if err != nil {
		t.Errorf("%s: malformed reference xCard: %v", label, err)
		return false
	}
	if strictXCardConversionCanonical(actual) != strictXCardConversionCanonical(expected) {
		t.Errorf("%s: xCard differs from the source semantics beyond property, parameter, TYPE-list, namespace-prefix, and formatting normalization", label)
		return false
	}
	return true
}

func strictXCardConversionPlainParts(document strictBoundaryDocument) (strictBoundaryDocument, []string, error) {
	ordinary := document
	ordinary.properties = nil
	var extensions []string
	for _, property := range document.properties {
		if property.base != "XML" {
			ordinary.properties = append(ordinary.properties, property)
			continue
		}
		root, err := strictParseXML([]byte(property.value))
		if err != nil {
			return ordinary, nil, fmt.Errorf("XML property %s is malformed: %w", property.name, err)
		}
		extensions = append(extensions, property.name+"|"+strictBoundaryParametersCanonical(property.params)+"|"+property.kind+"|"+strictXCardConversionCanonical(root))
	}
	sort.Strings(extensions)
	return ordinary, extensions, nil
}

func strictXCardConversionDefaultValueType(name string) string {
	base := strings.ToUpper(strings.TrimSpace(name))
	if dot := strings.LastIndex(base, "."); dot >= 0 {
		base = base[dot+1:]
	}
	switch base {
	case "SOURCE", "UID", "PHOTO", "IMPP", "GEO", "LOGO", "MEMBER", "SOUND", "URL", "KEY", "RELATED", "FBURL", "CALADRURI", "CALURI":
		return "uri"
	case "KIND", "XML", "FN", "N", "NICKNAME", "GENDER", "ADR", "TEL", "EMAIL", "TZ", "TITLE", "ROLE", "ORG", "CATEGORIES", "NOTE", "PRODID":
		return "text"
	case "BDAY", "ANNIVERSARY":
		return "date-and-or-time"
	case "REV":
		return "timestamp"
	case "LANG":
		return "language-tag"
	}
	return ""
}

func strictXCardConversionStripDefaultValue(line string) string {
	parts := strictICalSplitUnquoted(line, ':')
	if len(parts) < 2 {
		return line
	}
	nameAndParameters := strictICalSplitUnquoted(parts[0], ';')
	defaultType := strictXCardConversionDefaultValueType(nameAndParameters[0])
	if defaultType == "" {
		return line
	}
	kept := []string{nameAndParameters[0]}
	removed := false
	for _, parameter := range nameAndParameters[1:] {
		name, value, found := strings.Cut(parameter, "=")
		if !found || !strings.EqualFold(strings.TrimSpace(name), "VALUE") {
			kept = append(kept, parameter)
			continue
		}
		values := strictICalSplitUnquoted(value, ',')
		item := ""
		if len(values) == 1 {
			item = strings.TrimSpace(values[0])
			if len(item) >= 2 && strings.HasPrefix(item, `"`) && strings.HasSuffix(item, `"`) {
				item = item[1 : len(item)-1]
			}
		}
		if len(values) == 1 && strings.EqualFold(item, defaultType) {
			removed = true
			continue
		}
		kept = append(kept, parameter)
	}
	if !removed {
		return line
	}
	return strings.Join(kept, ";") + ":" + strings.Join(parts[1:], ":")
}

func strictXCardConversionNormalizeDefaultValues(body []byte) ([]byte, error) {
	lines, err := strictPayloadLogicalLines(body)
	if err != nil {
		return nil, err
	}
	var normalized strings.Builder
	for _, line := range lines {
		normalized.WriteString(strictXCardConversionStripDefaultValue(string(line)))
		normalized.WriteString("\r\n")
	}
	return []byte(normalized.String()), nil
}

func strictXCardConversionPlainEqual(expectedBody, actualBody []byte) error {
	expectedBody, err := strictXCardConversionNormalizeDefaultValues(expectedBody)
	if err != nil {
		return fmt.Errorf("invalid expected vCard: %w", err)
	}
	actualBody, err = strictXCardConversionNormalizeDefaultValues(actualBody)
	if err != nil {
		return fmt.Errorf("invalid returned vCard: %w", err)
	}
	expected, err := strictBoundaryParseDocument(expectedBody, "4.0")
	if err != nil {
		return fmt.Errorf("invalid expected vCard: %w", err)
	}
	actual, err := strictBoundaryParseDocument(actualBody, "4.0")
	if err != nil {
		return fmt.Errorf("invalid returned vCard: %w", err)
	}
	expectedOrdinary, expectedXML, err := strictXCardConversionPlainParts(expected)
	if err != nil {
		return fmt.Errorf("invalid expected vCard: %w", err)
	}
	actualOrdinary, actualXML, err := strictXCardConversionPlainParts(actual)
	if err != nil {
		return fmt.Errorf("invalid returned vCard: %w", err)
	}
	want := strictBoundaryCanonicalProperties(expectedOrdinary)
	got := strictBoundaryCanonicalProperties(actualOrdinary)
	if !reflect.DeepEqual(want, got) {
		missing, extra := strictBoundaryPropertyDiff(want, got)
		return fmt.Errorf("semantic properties differ; missing=%v extra=%v", missing, extra)
	}
	if !reflect.DeepEqual(expectedXML, actualXML) {
		missing, extra := strictBoundaryPropertyDiff(expectedXML, actualXML)
		return fmt.Errorf("XML properties differ; missing=%v extra=%v", missing, extra)
	}
	return nil
}

func strictXCardConversionExpectMediaType(t *harness.T, label, contentType string) bool {
	mediaType, parameters, err := mime.ParseMediaType(contentType)
	if err != nil {
		t.Errorf("%s: invalid Content-Type %q: %v", label, contentType, err)
		return false
	}
	valid := true
	if !strings.EqualFold(mediaType, strictXCardConversionMediaType) {
		t.Errorf("%s: media type = %q, want %s", label, mediaType, strictXCardConversionMediaType)
		valid = false
	}
	if version := parameters["version"]; version != "" && version != "4.0" {
		t.Errorf("%s: xCard version = %q, want 4.0", label, version)
		valid = false
	}
	return valid
}

func strictXCardConversionDataMediaType(t *harness.T, label string, data *strictXMLNode) bool {
	contentType := strictXMLAttr(data, "", "content-type")
	valid := strictXCardConversionExpectMediaType(t, label, contentType)
	_, parameters, err := mime.ParseMediaType(contentType)
	if err != nil {
		return false
	}
	attributeVersion := strictXMLAttr(data, "", "version")
	parameterVersion := parameters["version"]
	if attributeVersion != "" && parameterVersion != "" && attributeVersion != parameterVersion {
		t.Errorf("%s: conflicting address-data versions %q and %q", label, attributeVersion, parameterVersion)
		valid = false
	}
	version := attributeVersion
	if version == "" {
		version = parameterVersion
	}
	if version == "" {
		version = "3.0"
	}
	if version != "4.0" {
		t.Errorf("%s: address-data version = %q, want 4.0", label, version)
		valid = false
	}
	return valid
}

func strictXCardConversionGET(ctx context.Context, t *harness.T, path, uid string) error {
	resp, err := t.Fixtures.Request(ctx, "GET", path, nil, map[string]string{"Accept": strictXCardConversionMediaType})
	if err != nil {
		return err
	}
	label := "19e.21a xCard GET"
	strictNoteStatus(t, label, resp)
	if resp.Status != 200 {
		t.Errorf("%s: HTTP %d, want 200", label, resp.Status)
		return fmt.Errorf("xCard GET returned HTTP %d", resp.Status)
	}
	if !strictXCardConversionExpectMediaType(t, label, resp.Headers.Get("Content-Type")) {
		return fmt.Errorf("xCard GET returned the wrong media type")
	}
	if !strictXCardConversionVerify(t, label, resp.Body, uid) {
		return fmt.Errorf("xCard GET changed the source semantics")
	}
	return nil
}

func strictXCardConversionReportBody(report, path, uid string) []byte {
	property := `<D:prop><C:address-data content-type="application/vcard+xml" version="4.0"/></D:prop>`
	if report == "addressbook-multiget" {
		return []byte(`<?xml version="1.0" encoding="utf-8"?><C:addressbook-multiget xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:carddav">` + property + `<D:href>` + xmlEsc(path) + `</D:href></C:addressbook-multiget>`)
	}
	filter := `<C:filter><C:prop-filter name="UID"><C:text-match>` + xmlEsc(uid) + `</C:text-match></C:prop-filter></C:filter>`
	return []byte(`<?xml version="1.0" encoding="utf-8"?><C:addressbook-query xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:carddav">` + property + filter + `</C:addressbook-query>`)
}

func strictXCardConversionVerifyReport(t *harness.T, label string, body []byte, path, uid string) bool {
	root, err := strictParseXML(body)
	if err != nil {
		t.Errorf("%s: malformed REPORT XML: %v", label, err)
		return false
	}
	if root.Name.Space != davNamespace || root.Name.Local != "multistatus" {
		t.Errorf("%s: response root is not DAV:multistatus", label)
		return false
	}
	responses := strictXMLChildren(root, davNamespace, "response")
	if len(responses) != 1 {
		t.Errorf("%s: response count = %d, want exactly one", label, len(responses))
		return false
	}
	response := responses[0]
	href := strings.TrimSpace(strictXMLText(strictXMLFirst(response, davNamespace, "href")))
	if href == "" || strictHrefPath(href) != strictHrefPath(path) {
		t.Errorf("%s: response href = %q, want %q", label, href, path)
		return false
	}
	valid := true
	if status := strictXMLText(strictXMLFirst(response, davNamespace, "status")); status != "" {
		code := strictStatusCode(t, label+" response status", status)
		if code < 200 || code >= 300 {
			t.Errorf("%s: response status = %q, want 2xx", label, status)
			valid = false
		}
	}
	if strictXMLDescendant(response, davNamespace, "error") != nil {
		t.Errorf("%s: successful response contains DAV:error", label)
		valid = false
	}
	nodes := strictCardReportDataNodes(response)
	data := strictXMLProperty(response, carddavNamespace, "address-data", 200)
	if len(nodes) != 1 || data == nil {
		t.Errorf("%s: address-data count = %d with 200 propstat %v, want exactly one", label, len(nodes), data != nil)
		return false
	}
	if !strictXCardConversionDataMediaType(t, label, data) {
		valid = false
	}
	if len(data.Children) != 0 {
		t.Errorf("%s: address-data contains XML child elements instead of an escaped text payload", label)
		return false
	}
	if !strictXCardConversionVerify(t, label, []byte(strings.TrimSpace(data.Text)), uid) {
		valid = false
	}
	return valid
}

func strictXCardConversionReport(ctx context.Context, t *harness.T, addressbook, path, uid, report string) error {
	depth := "1"
	if report == "addressbook-multiget" {
		depth = "0"
	}
	resp, err := t.Fixtures.Request(ctx, "REPORT", addressbook, strictXCardConversionReportBody(report, path, uid), map[string]string{
		"Depth": depth, "Accept": strictXCardConversionMediaType, "Content-Type": "application/xml; charset=utf-8",
	})
	if err != nil {
		return err
	}
	label := "19e.21a xCard " + report
	strictNoteStatus(t, label, resp)
	if resp.Status != 207 {
		t.Errorf("%s: HTTP %d, want 207", label, resp.Status)
		return fmt.Errorf("%s returned HTTP %d", report, resp.Status)
	}
	if !strictXCardConversionVerifyReport(t, label, resp.Body, path, uid) {
		return fmt.Errorf("%s returned invalid xCard data", report)
	}
	return nil
}

func strictXCardConversionSourceGET(ctx context.Context, t *harness.T, path string, source []byte) error {
	resp, err := t.Fixtures.Request(ctx, "GET", path, nil, map[string]string{"Accept": strictExtensionVCard4MediaType})
	if err != nil {
		return err
	}
	label := "19e.21a source preservation"
	strictNoteStatus(t, label, resp)
	if resp.Status != 200 {
		t.Errorf("%s: HTTP %d, want 200", label, resp.Status)
		return fmt.Errorf("source GET returned HTTP %d", resp.Status)
	}
	valid := strictCardConversionMediaType(t, label, resp.Headers.Get("Content-Type"), "4.0")
	if err := strictXCardConversionPlainEqual(source, resp.Body); err != nil {
		t.Errorf("%s: %v", label, err)
		valid = false
	}
	if !valid {
		return fmt.Errorf("source vCard changed semantically")
	}
	return nil
}

func strictXCardConversionRun(ctx context.Context, t *harness.T) error {
	addressbook, err := strictCardReportCreateAddressbook(ctx, t, "strict-xcard-conversion")
	if err != nil {
		return err
	}
	formats, err := strictCardDataFormats(ctx, t, addressbook)
	if err != nil {
		return err
	}
	text4 := false
	xcard4 := false
	for _, format := range formats {
		if format.MediaType == "text/vcard" && format.Version == "4.0" {
			text4 = true
		}
		if format.MediaType == strictXCardConversionMediaType && format.Version == "4.0" {
			xcard4 = true
		}
	}
	if !text4 {
		return fmt.Errorf("address book does not advertise text/vCard 4.0 storage: %w", fixtures.ErrUnsupported)
	}
	if !xcard4 {
		return fmt.Errorf("address book does not advertise xCard 4.0: %w", fixtures.ErrUnsupported)
	}
	uid := fmt.Sprintf("urn:caldavtest:xcard-structured:%x", t.Fixtures.RNG().Uint64())
	path := fixtures.JoinPath(addressbook, "structured.vcf")
	source := strictXCardConversionSource(uid)
	t.Fixtures.Track(path)
	created, err := t.Fixtures.Request(ctx, "PUT", path, source, map[string]string{"Content-Type": strictExtensionVCard4MediaType})
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19e.21a structured source PUT", created)
	if created.Status < 200 || created.Status >= 300 {
		t.Errorf("19e.21a structured source PUT: HTTP %d, want 2xx", created.Status)
		return fmt.Errorf("structured source fixture was not stored")
	}
	if err := strictXCardConversionGET(ctx, t, path, uid); err != nil {
		return err
	}
	for _, report := range []string{"addressbook-query", "addressbook-multiget"} {
		if err := strictXCardConversionReport(ctx, t, addressbook, path, uid, report); err != nil {
			return err
		}
	}
	return strictXCardConversionSourceGET(ctx, t, path, source)
}

func registerStrictXCardConversion(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-xcard-conversion",
		Cases: []harness.Case{
			{
				ID: "19e.21a-xcard-structured-conversion", Group: "strict-xcard-conversion", Kind: harness.Positive,
				Requires: []string{"addressbook"}, RequiresFunc: xcardRequired,
				Run: strictXCardConversionRun,
			},
		},
	})
}
