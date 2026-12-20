package groups

import (
	"context"
	"encoding/xml"
	"fmt"
	"math/big"
	"sort"
	"strconv"
	"strings"

	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

type strictXCardValueFixture struct {
	name     string
	property string
	expected string
}

func strictXCardValueFixtures() []strictXCardValueFixture {
	return []strictXCardValueFixture{
		{name: "bday-basic", property: "BDAY;CALSCALE=gregorian:19960415", expected: `<bday><parameters><calscale><text>gregorian</text></calscale></parameters><date>19960415</date></bday>`},
		{name: "bday-reduced", property: "BDAY:1985-04", expected: `<bday><date>1985-04</date></bday>`},
		{name: "bday-truncated", property: "BDAY:---12", expected: `<bday><date>---12</date></bday>`},
		{name: "bday-text", property: "BDAY;VALUE=text:circa 1800", expected: `<bday><text>circa 1800</text></bday>`},
		{name: "anniversary-date-time", property: "ANNIVERSARY:19870927T083000-0600", expected: `<anniversary><date-time>19870927T083000-0600</date-time></anniversary>`},
		{name: "anniversary-time", property: "ANNIVERSARY:T102200-0800", expected: `<anniversary><time>102200-0800</time></anniversary>`},
		{name: "anniversary-truncated", property: "ANNIVERSARY:--1022T1400", expected: `<anniversary><date-time>--1022T1400</date-time></anniversary>`},
		{name: "rev-offset", property: "REV:19961022T140000-05", expected: `<rev><timestamp>19961022T140000-05</timestamp></rev>`},
		{name: "tel-text", property: "TEL;VALUE=text:+1-555-0100", expected: `<tel><text>+1-555-0100</text></tel>`},
		{name: "tz-text", property: "TZ;VALUE=text:America/New_York", expected: `<tz><text>America/New_York</text></tz>`},
		{name: "key-text", property: "KEY;VALUE=text:public key material", expected: `<key><text>public key material</text></key>`},
		{name: "related-text", property: "RELATED;VALUE=text:Jane Doe", expected: `<related><text>Jane Doe</text></related>`},
		{name: "related-uri", property: "RELATED;VALUE=uri:urn:uuid:d89c9c7a-2e1b-4832-82de-7e992d95faa5", expected: `<related><uri>urn:uuid:d89c9c7a-2e1b-4832-82de-7e992d95faa5</uri></related>`},
		{name: "boolean-case", property: "X-CALDAVTEST-BOOLEAN;VALUE=boolean:TRUE", expected: `<x-caldavtest-boolean><boolean>true</boolean></x-caldavtest-boolean>`},
		{name: "integer-lexical", property: "X-CALDAVTEST-INTEGER;VALUE=integer:+0010", expected: `<x-caldavtest-integer><integer>10</integer></x-caldavtest-integer>`},
		{name: "float-lexical", property: "X-CALDAVTEST-FLOAT;VALUE=float:+001.2500", expected: `<x-caldavtest-float><float>1.25</float></x-caldavtest-float>`},
		{name: "language-case", property: "LANG:FR-CA", expected: `<lang><language-tag>fr-ca</language-tag></lang>`},
	}
}

func strictXCardValueSource(uid string, fixture strictXCardValueFixture) []byte {
	lines := []string{"BEGIN:VCARD", "VERSION:4.0", "UID:" + uid, "FN:Value Contact", fixture.property, "END:VCARD"}
	return []byte(strings.Join(lines, "\r\n") + "\r\n")
}

func strictXCardValueExpected(uid string, fixture strictXCardValueFixture) []byte {
	return []byte(`<?xml version="1.0" encoding="UTF-8"?><vcards xmlns="` + strictCardXCardNamespace + `"><vcard><uid><uri>` + xmlEsc(uid) + `</uri></uid><fn><text>Value Contact</text></fn>` + fixture.expected + `</vcard></vcards>`)
}

func strictXCardValueScalar(node *strictXMLNode) string {
	text := node.Text
	if node.Name.Space != strictCardXCardNamespace {
		return text
	}
	trimmed := strings.TrimSpace(text)
	switch node.Name.Local {
	case "boolean":
		switch strings.ToLower(trimmed) {
		case "true", "1":
			return "true"
		case "false", "0":
			return "false"
		}
	case "integer", "sourceid":
		var integer big.Int
		if _, ok := integer.SetString(trimmed, 10); ok {
			return integer.String()
		}
	case "float":
		value, err := strconv.ParseFloat(trimmed, 64)
		if err == nil {
			if value == 0 {
				value = 0
			}
			return strconv.FormatFloat(value, 'g', -1, 64)
		}
	case "date", "time", "date-time", "timestamp", "utc-offset", "uri", "language-tag":
		return trimmed
	}
	return text
}

func strictXCardValueCanonical(node *strictXMLNode) string {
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
		fmt.Fprintf(&builder, "%q", strictXCardValueScalar(node))
	}
	children := make([]string, 0, len(node.Children))
	for _, child := range node.Children {
		children = append(children, strictXCardValueCanonical(child))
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

func strictXCardValueVerify(t *harness.T, label string, body []byte, uid string, fixture strictXCardValueFixture) bool {
	actual, err := strictParseXML(body)
	if err != nil {
		t.Errorf("%s: malformed xCard XML: %v", label, err)
		return false
	}
	expected, err := strictParseXML(strictXCardValueExpected(uid, fixture))
	if err != nil {
		t.Errorf("%s: malformed reference xCard: %v", label, err)
		return false
	}
	if strictXCardValueCanonical(actual) != strictXCardValueCanonical(expected) {
		t.Errorf("%s: xCard value or structure differs from the source semantics", label)
		return false
	}
	return true
}

func strictXCardValueGET(ctx context.Context, t *harness.T, path, uid string, fixture strictXCardValueFixture) error {
	resp, err := t.Fixtures.Request(ctx, "GET", path, nil, map[string]string{"Accept": strictXCardConversionMediaType})
	if err != nil {
		return err
	}
	label := "19e.21b " + fixture.name + " xCard GET"
	strictNoteStatus(t, label, resp)
	if resp.Status != 200 {
		t.Errorf("%s: HTTP %d, want 200", label, resp.Status)
		return fmt.Errorf("%s returned HTTP %d", fixture.name, resp.Status)
	}
	if !strictXCardConversionExpectMediaType(t, label, resp.Headers.Get("Content-Type")) {
		return fmt.Errorf("%s returned the wrong media type", fixture.name)
	}
	if !strictXCardValueVerify(t, label, resp.Body, uid, fixture) {
		return fmt.Errorf("%s changed the source value semantics", fixture.name)
	}
	return nil
}

func strictXCardValueSourceGET(ctx context.Context, t *harness.T, path string, source []byte, fixture strictXCardValueFixture) error {
	resp, err := t.Fixtures.Request(ctx, "GET", path, nil, map[string]string{"Accept": strictExtensionVCard4MediaType})
	if err != nil {
		return err
	}
	label := "19e.21b " + fixture.name + " source preservation"
	strictNoteStatus(t, label, resp)
	if resp.Status != 200 {
		t.Errorf("%s: HTTP %d, want 200", label, resp.Status)
		return fmt.Errorf("%s source GET returned HTTP %d", fixture.name, resp.Status)
	}
	valid := strictCardConversionMediaType(t, label, resp.Headers.Get("Content-Type"), "4.0")
	if err := strictXCardConversionPlainEqual(source, resp.Body); err != nil {
		t.Errorf("%s: %v", label, err)
		valid = false
	}
	if !valid {
		return fmt.Errorf("%s source vCard changed semantically", fixture.name)
	}
	return nil
}

func strictXCardValueRunFixture(ctx context.Context, t *harness.T, addressbook string, fixture strictXCardValueFixture) error {
	uid := fmt.Sprintf("urn:caldavtest:xcard-value:%s:%x", fixture.name, t.Fixtures.RNG().Uint64())
	path := fixtures.JoinPath(addressbook, fixture.name+".vcf")
	source := strictXCardValueSource(uid, fixture)
	t.Fixtures.Track(path)
	created, err := t.Fixtures.Request(ctx, "PUT", path, source, map[string]string{"Content-Type": strictExtensionVCard4MediaType})
	if err != nil {
		return err
	}
	label := "19e.21b " + fixture.name + " source PUT"
	strictNoteStatus(t, label, created)
	if created.Status < 200 || created.Status >= 300 {
		t.Errorf("%s: HTTP %d, want 2xx", label, created.Status)
		return fmt.Errorf("%s source fixture was not stored", fixture.name)
	}
	if err := strictXCardValueGET(ctx, t, path, uid, fixture); err != nil {
		return err
	}
	return strictXCardValueSourceGET(ctx, t, path, source, fixture)
}

func strictXCardValueRun(ctx context.Context, t *harness.T) error {
	addressbook, err := strictCardReportCreateAddressbook(ctx, t, "strict-xcard-values")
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
	for _, fixture := range strictXCardValueFixtures() {
		if err := strictXCardValueRunFixture(ctx, t, addressbook, fixture); err != nil {
			return err
		}
	}
	return nil
}

func registerStrictXCardValues(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-xcard-values",
		Cases: []harness.Case{
			{
				ID: "19e.21b-xcard-value-conversion", Group: "strict-xcard-values", Kind: harness.Positive,
				Requires: []string{"addressbook"}, RequiresFunc: xcardRequired,
				Run: strictXCardValueRun,
			},
		},
	})
}
