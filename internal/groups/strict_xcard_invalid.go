package groups

import (
	"context"
	"encoding/xml"
	"fmt"
	"mime"
	"sort"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

const (
	strictXCardInvalidInputMediaType = "application/vcard+xml; charset=utf-8"
	strictXCardInvalidFN             = `<fn><text>Structured Contact</text></fn>`
	strictXCardInvalidN              = `<n><surname>Contact</surname><given>Structured</given><additional></additional><prefix>Dr.</prefix><suffix>Jr.</suffix></n>`
	strictXCardInvalidADR            = `<adr><pobox>Suite 5</pobox><ext></ext><street>1 Main Street</street><locality>Springfield</locality><region>IL</region><code>12345</code><country>USA</country></adr>`
	strictXCardInvalidTEL            = `<tel><parameters><type><text>work</text><text>voice</text></type><pref><integer>1</integer></pref></parameters><uri>tel:+1-555-0100</uri></tel>`
	strictXCardInvalidGEO            = `<geo><uri>geo:37.386013,-122.082932</uri></geo>`
	strictXCardInvalidBDAY           = `<bday><date>--0203</date></bday>`
	strictXCardInvalidLANG           = `<lang><language-tag>fr</language-tag></lang>`
	strictXCardInvalidX              = `<x-caldavtest-coffee><parameters><x-caldavtest-meta><text>Metadata</text></x-caldavtest-meta></parameters><unknown>Stenophylla;Guinea\,Africa</unknown></x-caldavtest-coffee>`
)

type strictXCardInvalidProbe struct {
	name          string
	contentType   string
	preconditions []string
	mutate        func(string) string
}

func strictXCardInvalidControl(uid string) string {
	return `<?xml version="1.0" encoding="UTF-8"?><vcards xmlns="` + strictCardXCardNamespace + `"><vcard><uid><uri>` + uid + `</uri></uid><group name="contact"><fn><text>Structured Contact</text></fn><email><parameters><type><text>work</text></type></parameters><text>contact@example.test</text></email></group>` + strictXCardInvalidN + strictXCardInvalidADR + strictXCardInvalidTEL + strictXCardInvalidGEO + strictXCardInvalidBDAY + strictXCardInvalidLANG + strictXCardInvalidX + `</vcard></vcards>`
}

func strictXCardInvalidReplace(old, new string) func(string) string {
	return func(body string) string {
		return strings.Replace(body, old, new, 1)
	}
}

func strictXCardInvalidProbes() []strictXCardInvalidProbe {
	valid := "valid-address-data"
	return []strictXCardInvalidProbe{
		{name: "malformed-xml", preconditions: []string{valid}, mutate: func(string) string { return `<vcards` }},
		{name: "trailing-root", preconditions: []string{valid}, mutate: func(body string) string { return body + body }},
		{name: "root-name", preconditions: []string{valid}, mutate: func(body string) string {
			body = strings.Replace(body, "<vcards", "<vcard", 1)
			return strings.Replace(body, "</vcards>", "</vcard>", 1)
		}},
		{name: "root-namespace", preconditions: []string{valid}, mutate: strictXCardInvalidReplace(strictCardXCardNamespace, "urn:example:invalid-vcard")},
		{name: "empty-vcards", preconditions: []string{valid}, mutate: func(string) string { return `<vcards xmlns="` + strictCardXCardNamespace + `"></vcards>` }},
		{name: "uppercase-property", preconditions: []string{valid}, mutate: strictXCardInvalidReplace(strictXCardInvalidFN, `<FN><text>Structured Contact</text></FN>`)},
		{name: "fn-missing-value", preconditions: []string{valid}, mutate: strictXCardInvalidReplace(strictXCardInvalidFN, `<fn/>`)},
		{name: "missing-fn", preconditions: []string{valid}, mutate: strictXCardInvalidReplace(strictXCardInvalidFN, "")},
		{name: "duplicate-fn", preconditions: []string{valid}, mutate: strictXCardInvalidReplace(strictXCardInvalidFN, strictXCardInvalidFN+strictXCardInvalidFN)},
		{name: "n-missing-surname", preconditions: []string{valid}, mutate: strictXCardInvalidReplace("<surname>Contact</surname>", "")},
		{name: "n-order", preconditions: []string{valid}, mutate: strictXCardInvalidReplace(strictXCardInvalidN, `<n><given>Structured</given><surname>Contact</surname><additional></additional><prefix>Dr.</prefix><suffix>Jr.</suffix></n>`)},
		{name: "adr-missing-street", preconditions: []string{valid}, mutate: strictXCardInvalidReplace("<street>1 Main Street</street>", "")},
		{name: "adr-order", preconditions: []string{valid}, mutate: strictXCardInvalidReplace(strictXCardInvalidADR, `<adr><pobox>Suite 5</pobox><ext></ext><locality>Springfield</locality><street>1 Main Street</street><region>IL</region><code>12345</code><country>USA</country></adr>`)},
		{name: "group-missing-name", preconditions: []string{valid}, mutate: strictXCardInvalidReplace(`<group name="contact">`, `<group>`)},
		{name: "parameter-outside", preconditions: []string{valid}, mutate: strictXCardInvalidReplace(strictXCardInvalidTEL, `<tel><uri>tel:+1-555-0100</uri><parameters><type><text>work</text><text>voice</text></type><pref><integer>1</integer></pref></parameters></tel>`)},
		{name: "type-value", preconditions: []string{valid}, mutate: strictXCardInvalidReplace(`<type><text>work</text><text>voice</text></type>`, `<type><integer>1</integer></type>`)},
		{name: "pref-text", preconditions: []string{valid}, mutate: strictXCardInvalidReplace(`<pref><integer>1</integer></pref>`, `<pref><text>1</text></pref>`)},
		{name: "pref-range", preconditions: []string{valid}, mutate: strictXCardInvalidReplace(`<pref><integer>1</integer></pref>`, `<pref><integer>101</integer></pref>`)},
		{name: "geo-value", preconditions: []string{valid}, mutate: strictXCardInvalidReplace(strictXCardInvalidGEO, `<geo><text>geo:37.386013,-122.082932</text></geo>`)},
		{name: "bday-date", preconditions: []string{valid}, mutate: strictXCardInvalidReplace(strictXCardInvalidBDAY, `<bday><date>2026-02-30</date></bday>`)},
		{name: "lang-tag", preconditions: []string{valid}, mutate: strictXCardInvalidReplace(strictXCardInvalidLANG, `<lang><language-tag>not a language tag</language-tag></lang>`)},
	}
}

func strictXCardInvalidVersionProbe() strictXCardInvalidProbe {
	return strictXCardInvalidProbe{
		name: "unsupported-version", contentType: "application/vcard+xml; version=9.9; charset=utf-8",
		preconditions: []string{"supported-address-data", "valid-address-data"},
	}
}

func strictXCardInvalidCanonical(node *strictXMLNode) string {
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
		children = append(children, strictXCardInvalidCanonical(child))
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

func strictXCardInvalidVerify(t *harness.T, label string, body []byte, uid string) bool {
	root, err := strictParseXML(body)
	if err != nil {
		t.Errorf("%s: invalid xCard XML: %v", label, err)
		return false
	}
	expected, err := strictParseXML([]byte(strictXCardInvalidControl(uid)))
	if err != nil {
		t.Errorf("%s: invalid reference xCard: %v", label, err)
		return false
	}
	if strictXCardInvalidCanonical(root) != strictXCardInvalidCanonical(expected) {
		t.Errorf("%s: xCard differs from the valid control beyond property, parameter, TYPE-list, and formatting normalization", label)
		return false
	}
	return true
}

func strictXCardInvalidExpectedVCard(uid string) []byte {
	return []byte("BEGIN:VCARD\r\nVERSION:4.0\r\nUID:" + uid + "\r\ncontact.FN:Structured Contact\r\ncontact.EMAIL;TYPE=work:contact@example.test\r\nN:Contact;Structured;;Dr.;Jr.\r\nADR:Suite 5;;1 Main Street;Springfield;IL;12345;USA\r\nTEL;TYPE=work,voice;PREF=1:tel:+1-555-0100\r\nGEO:geo:37.386013,-122.082932\r\nBDAY:--0203\r\nLANG:fr\r\nX-CALDAVTEST-COFFEE;X-CALDAVTEST-META=Metadata:Stenophylla;Guinea\\,Africa\r\nEND:VCARD\r\n")
}

func strictXCardInvalidSameTokens(actual, expected string) bool {
	actualParts := strings.Split(actual, ",")
	expectedParts := strings.Split(expected, ",")
	if len(actualParts) != len(expectedParts) {
		return false
	}
	used := make([]bool, len(actualParts))
	for _, expectedPart := range expectedParts {
		found := false
		for index, actualPart := range actualParts {
			if !used[index] && strings.EqualFold(strings.TrimSpace(actualPart), strings.TrimSpace(expectedPart)) {
				used[index] = true
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func strictXCardInvalidHarmlessValueParameter(name, value string) bool {
	defaultTypes := map[string]string{
		"VERSION": "text", "UID": "uri", "FN": "text", "EMAIL": "text",
		"N": "text", "ADR": "text", "TEL": "uri", "GEO": "uri",
		"BDAY": "date", "LANG": "language-tag",
	}
	defaultType, ok := defaultTypes[name]
	return ok && strings.EqualFold(value, defaultType)
}

func strictXCardInvalidVerifyVCard(t *harness.T, label string, body []byte, uid string) bool {
	actual := strictExtensionContentProperties(body)
	expected := strictExtensionContentProperties(strictXCardInvalidExpectedVCard(uid))
	valid := true
	if len(actual) != len(expected) || len(actual) != 11 {
		t.Errorf("%s: plain vCard property count = %d, want 11", label, len(actual))
		valid = false
	}
	used := make([]bool, len(actual))
	for _, wanted := range expected {
		found := false
		for index, candidate := range actual {
			if used[index] || candidate.Name != wanted.Name || candidate.Group != wanted.Group || strings.Join(candidate.Components, "/") != strings.Join(wanted.Components, "/") || candidate.Value != wanted.Value {
				continue
			}
			matches := true
			for name, value := range wanted.Parameters {
				actualValue, ok := candidate.Parameters[name]
				if !ok || name == "TYPE" && !strictXCardInvalidSameTokens(actualValue, value) || name != "TYPE" && actualValue != value {
					matches = false
					break
				}
			}
			for name, value := range candidate.Parameters {
				if _, ok := wanted.Parameters[name]; ok {
					continue
				}
				if name == "VALUE" && strictXCardInvalidHarmlessValueParameter(wanted.Name, value) {
					continue
				}
				matches = false
				break
			}
			if matches {
				used[index] = true
				found = true
				break
			}
		}
		if !found {
			t.Errorf("%s: plain vCard property %s%s with exact value and parameters is missing or duplicated", label, wanted.Group, wanted.Name)
			valid = false
		}
	}
	return valid
}

func strictXCardInvalidMediaType(t *harness.T, label, contentType string) bool {
	mediaType, parameters, err := mime.ParseMediaType(contentType)
	if err != nil || mediaType != "application/vcard+xml" {
		t.Errorf("%s: Content-Type = %q, want application/vcard+xml", label, contentType)
		return false
	}
	if version := parameters["version"]; version != "" && version != "4.0" {
		t.Errorf("%s: xCard version = %q, want 4.0", label, version)
		return false
	}
	return true
}

func strictXCardInvalidPut(ctx context.Context, t *harness.T, path, contentType string, body []byte) (*client.Response, error) {
	t.Fixtures.Track(path)
	return t.Fixtures.Request(ctx, "PUT", path, body, map[string]string{"Content-Type": contentType})
}

func strictXCardInvalidGet(ctx context.Context, t *harness.T, label, path, uid string) (bool, error) {
	resp, err := t.Client.Do(ctx, client.Request{Method: "GET", Path: path, Headers: map[string]string{"Accept": strictXCardInvalidInputMediaType}})
	if err != nil {
		return false, err
	}
	strictNoteStatus(t, label, resp)
	if resp.Status != 200 {
		t.Errorf("%s: GET status = %d, want 200", label, resp.Status)
		return false, nil
	}
	valid := strictXCardInvalidMediaType(t, label, resp.Headers.Get("Content-Type"))
	return strictXCardInvalidVerify(t, label, resp.Body, uid) && valid, nil
}

func strictXCardInvalidExpectError(t *harness.T, label string, resp *client.Response, preconditions []string) bool {
	strictNoteStatus(t, label, resp)
	valid := true
	if resp.Status < 400 || resp.Status >= 600 {
		t.Errorf("%s: rejection status = %d, want non-2xx 4xx/5xx", label, resp.Status)
		valid = false
	}
	root, err := strictParseXML(resp.Body)
	if err != nil {
		t.Errorf("%s: invalid error XML: %v", label, err)
		return false
	}
	if root.Name.Space != davNamespace || root.Name.Local != "error" {
		t.Errorf("%s: error root = %s %s, want DAV:error", label, root.Name.Space, root.Name.Local)
		valid = false
	}
	matched := false
	for _, child := range root.Children {
		if child.Name.Space != carddavNamespace {
			continue
		}
		for _, precondition := range preconditions {
			if child.Name.Local == precondition {
				matched = true
			}
		}
	}
	if !matched {
		t.Errorf("%s: error preconditions do not contain %v in %s", label, preconditions, carddavNamespace)
		valid = false
	}
	if strictXMLDescendant(root, davNamespace, "response") != nil {
		t.Errorf("%s: rejection contains DAV:response", label)
		valid = false
	}
	if strictCardConversionDataLeak(root) {
		t.Errorf("%s: rejection contains address data", label)
		valid = false
	}
	return valid
}

func strictXCardInvalidRunProbe(ctx context.Context, t *harness.T, addressbook string, probe strictXCardInvalidProbe, overwrite bool) error {
	variant := "create"
	if overwrite {
		variant = "overwrite"
	}
	label := "19e.22 " + probe.name + " " + variant
	uid := fmt.Sprintf("urn:caldavtest:xcard-invalid:%s-%s-%x", probe.name, variant, t.Fixtures.RNG().Uint64())
	path := fixtures.JoinPath(addressbook, probe.name+"-"+variant+".xml")
	validBody := []byte(strictXCardInvalidControl(uid))
	if overwrite {
		resp, err := strictXCardInvalidPut(ctx, t, path, strictXCardInvalidInputMediaType, validBody)
		if err != nil {
			return err
		}
		strictNoteStatus(t, label+" baseline PUT", resp)
		if resp.Status < 200 || resp.Status >= 300 {
			t.Errorf("%s: valid baseline PUT status = %d, want 2xx: %s", label, resp.Status, resp.Body)
			return fmt.Errorf("%s valid baseline was not stored", label)
		}
		valid, err := strictXCardInvalidGet(ctx, t, label+" baseline GET", path, uid)
		if err != nil {
			return err
		}
		if !valid {
			return fmt.Errorf("%s valid baseline retrieval failed", label)
		}
	}
	body := validBody
	if probe.mutate != nil {
		body = []byte(probe.mutate(string(validBody)))
	}
	contentType := probe.contentType
	if contentType == "" {
		contentType = strictXCardInvalidInputMediaType
	}
	resp, err := strictXCardInvalidPut(ctx, t, path, contentType, body)
	if err != nil {
		return err
	}
	strictXCardInvalidExpectError(t, label+" rejection", resp, probe.preconditions)
	if overwrite {
		_, err := strictXCardInvalidGet(ctx, t, label+" preserved baseline", path, uid)
		return err
	}
	stored, err := t.Client.Do(ctx, client.Request{Method: "GET", Path: path, Headers: map[string]string{"Accept": strictXCardInvalidInputMediaType}})
	if err != nil {
		return err
	}
	strictNoteStatus(t, label+" rejected create GET", stored)
	if stored.Status != 404 {
		t.Errorf("%s: rejected create GET status = %d, want 404", label, stored.Status)
	}
	return nil
}

func strictXCardInvalidRunControl(ctx context.Context, t *harness.T, addressbook string, text4 bool) error {
	uid := fmt.Sprintf("urn:caldavtest:xcard-invalid:control-%x", t.Fixtures.RNG().Uint64())
	path := fixtures.JoinPath(addressbook, "control.xml")
	resp, err := strictXCardInvalidPut(ctx, t, path, strictXCardInvalidInputMediaType, []byte(strictXCardInvalidControl(uid)))
	if err != nil {
		return err
	}
	label := "19e.22 valid xCard control"
	strictNoteStatus(t, label+" PUT", resp)
	if resp.Status < 200 || resp.Status >= 300 {
		t.Errorf("%s PUT status = %d, want 2xx: %s", label, resp.Status, resp.Body)
		return fmt.Errorf("valid xCard control was not stored")
	}
	valid, err := strictXCardInvalidGet(ctx, t, label+" xCard GET", path, uid)
	if err != nil {
		return err
	}
	if !valid {
		return fmt.Errorf("valid xCard control retrieval failed")
	}
	if !text4 {
		t.Notef("19e.22 text/vCard 4.0 retrieval skipped")
		return nil
	}
	stored, err := t.Client.Do(ctx, client.Request{Method: "GET", Path: path, Headers: map[string]string{"Accept": strictExtensionVCard4MediaType}})
	if err != nil {
		return err
	}
	strictNoteStatus(t, label+" plain vCard GET", stored)
	if stored.Status != 200 {
		t.Errorf("%s plain vCard GET status = %d, want 200", label, stored.Status)
		return fmt.Errorf("valid xCard plain vCard control retrieval failed")
	}
	mediaValid := strictCardConversionMediaType(t, label+" plain vCard GET", stored.Headers.Get("Content-Type"), "4.0")
	vCardValid := strictXCardInvalidVerifyVCard(t, label+" plain vCard GET", stored.Body, uid)
	if !mediaValid || !vCardValid {
		return fmt.Errorf("valid xCard control conversion failed")
	}
	return nil
}

func strictXCardInvalidRun(ctx context.Context, t *harness.T) error {
	addressbook, err := strictCardReportCreateAddressbook(ctx, t, "strict-xcard-invalid")
	if err != nil {
		return err
	}
	formats, err := strictCardDataFormats(ctx, t, addressbook)
	if err != nil {
		return err
	}
	inputAdvertised := false
	text4 := false
	version99 := false
	for _, format := range formats {
		if format.MediaType == "application/vcard+xml" {
			inputAdvertised = true
			if format.Version == "9.9" {
				version99 = true
			}
		}
		if format.MediaType == "text/vcard" && format.Version == "4.0" {
			text4 = true
		}
	}
	if !inputAdvertised {
		return fmt.Errorf("xCard input is not advertised for this address book: %w", fixtures.ErrUnsupported)
	}
	if err := strictXCardInvalidRunControl(ctx, t, addressbook, text4); err != nil {
		return err
	}
	probes := strictXCardInvalidProbes()
	if version99 {
		t.Notef("19e.22 unsupported-version variants skipped")
	} else {
		probes = append(probes, strictXCardInvalidVersionProbe())
	}
	for _, probe := range probes {
		for _, overwrite := range []bool{false, true} {
			if err := strictXCardInvalidRunProbe(ctx, t, addressbook, probe, overwrite); err != nil {
				return err
			}
		}
	}
	return nil
}

func registerStrictXCardInvalid(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-xcard-invalid",
		Cases: []harness.Case{
			{
				ID: "19e.22-xcard-invalid-input", Group: "strict-xcard-invalid", Kind: harness.Negative,
				Requires: []string{"addressbook"}, RequiresFunc: xcardRequired,
				Run: strictXCardInvalidRun,
			},
		},
	})
}
