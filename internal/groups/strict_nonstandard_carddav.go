package groups

import (
	"context"
	"fmt"
	"mime"
	"strings"

	"caldavtest/internal/dav"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

type strictNonstandardCardSelection struct {
	name string
	data string
	full bool
	want func(string, string) []strictExtensionExpectedProperty
}

func strictNonstandardCardPath() []string {
	return []string{"VCARD"}
}

func strictNonstandardCardProperty(name, group, value, parameter, parameterValue string) strictExtensionExpectedProperty {
	return strictExtensionExpectedProperty{Path: strictNonstandardCardPath(), Name: name, Group: group, Value: value, Parameter: parameter, ParameterValue: parameterValue}
}

func strictNonstandardCardTelValue(version, number string) string {
	if version == "4.0" {
		return "tel:+1-555-" + number
	}
	return "+1-555-" + number
}

func strictNonstandardCardBody(version, uid string) []byte {
	lines := []string{
		"BEGIN:VCARD",
		"VERSION:" + version,
		"UID:" + uid,
		"FN:Extension Selection",
		"N:Selection;Extension;;;",
		strings.ToLower(strictExtensionProperty) + ":address-property-value",
		strictExtensionParameter + ";x-caldavtest-meta=address-parameter-metadata:address-parameter-value",
		"TEL;TYPE=VOICE:" + strictNonstandardCardTelValue(version, "0100"),
		strictExtensionGroupOne + ".TEL;TYPE=WORK:" + strictNonstandardCardTelValue(version, "0101"),
		strictExtensionGroupTwo + ".TEL;TYPE=HOME:" + strictNonstandardCardTelValue(version, "0102"),
		strictExtensionGroupedProperty + ";X-CALDAVTEST-META=ungrouped-metadata:ungrouped-value",
		strings.ToLower(strictExtensionGroupOne) + "." + strictExtensionGroupedProperty + ";X-CALDAVTEST-META=group-one-metadata:group-one-value",
		strictExtensionGroupTwo + "." + strictExtensionGroupedProperty + ";X-CALDAVTEST-META=group-two-metadata:group-two-value",
		"END:VCARD",
	}
	for i, line := range lines {
		if strings.HasPrefix(strings.ToUpper(line), strictExtensionGroupOne+"."+strictExtensionGroupedProperty) {
			lines[i] = strings.Replace(line, ";X-CALDAVTEST-META=", "\r\n ;X-CALDAVTEST-META=", 1)
		}
	}
	return []byte(strings.Join(lines, "\r\n") + "\r\n")
}

func strictNonstandardCardBaseExtensionProperties() []strictExtensionExpectedProperty {
	return []strictExtensionExpectedProperty{
		strictNonstandardCardProperty(strictExtensionProperty, "", "address-property-value", "", ""),
		strictNonstandardCardProperty(strictExtensionParameter, "", "address-parameter-value", "X-CALDAVTEST-META", "address-parameter-metadata"),
	}
}

func strictNonstandardCardExtensionGroupProperties(group string) []strictExtensionExpectedProperty {
	properties := []strictExtensionExpectedProperty{
		strictNonstandardCardProperty(strictExtensionGroupedProperty, "", "ungrouped-value", "X-CALDAVTEST-META", "ungrouped-metadata"),
		strictNonstandardCardProperty(strictExtensionGroupedProperty, strictExtensionGroupOne, "group-one-value", "X-CALDAVTEST-META", "group-one-metadata"),
		strictNonstandardCardProperty(strictExtensionGroupedProperty, strictExtensionGroupTwo, "group-two-value", "X-CALDAVTEST-META", "group-two-metadata"),
	}
	if group == "" {
		return properties
	}
	var selected []strictExtensionExpectedProperty
	for _, property := range properties {
		if property.Group == group {
			selected = append(selected, property)
		}
	}
	return selected
}

func strictNonstandardCardTelProperties(version, group string) []strictExtensionExpectedProperty {
	properties := []strictExtensionExpectedProperty{
		strictNonstandardCardProperty("TEL", "", strictNonstandardCardTelValue(version, "0100"), "TYPE", "VOICE"),
		strictNonstandardCardProperty("TEL", strictExtensionGroupOne, strictNonstandardCardTelValue(version, "0101"), "TYPE", "WORK"),
		strictNonstandardCardProperty("TEL", strictExtensionGroupTwo, strictNonstandardCardTelValue(version, "0102"), "TYPE", "HOME"),
	}
	for i := range properties {
		properties[i].ParameterEqualFold = true
	}
	if group == "" {
		return properties
	}
	var selected []strictExtensionExpectedProperty
	for _, property := range properties {
		if property.Group == group {
			selected = append(selected, property)
		}
	}
	return selected
}

func strictNonstandardCardFullProperties(version, uid string) []strictExtensionExpectedProperty {
	properties := []strictExtensionExpectedProperty{
		strictNonstandardCardProperty("VERSION", "", version, "", ""),
		strictNonstandardCardProperty("UID", "", uid, "", ""),
		strictNonstandardCardProperty("FN", "", "Extension Selection", "", ""),
		strictNonstandardCardProperty("N", "", "Selection;Extension;;;", "", ""),
	}
	properties = append(properties, strictNonstandardCardBaseExtensionProperties()...)
	properties = append(properties, strictNonstandardCardTelProperties(version, "")...)
	properties = append(properties, strictNonstandardCardExtensionGroupProperties("")...)
	return properties
}

func strictNonstandardCardSelections() []strictNonstandardCardSelection {
	return []strictNonstandardCardSelection{
		{name: "default-full", full: true, want: strictNonstandardCardFullProperties},
		{name: "explicit-allprop", data: `<C:allprop/>`, full: true, want: strictNonstandardCardFullProperties},
		{
			name: "x-properties-and-parameters", data: `<C:prop name="` + strictExtensionProperty + `"/><C:prop name="` + strictExtensionParameter + `"/>`,
			want: func(string, string) []strictExtensionExpectedProperty {
				return strictNonstandardCardBaseExtensionProperties()
			},
		},
		{
			name: "explicit-value", data: `<C:prop name="` + strictExtensionProperty + `" novalue="no"/>`,
			want: func(string, string) []strictExtensionExpectedProperty {
				return []strictExtensionExpectedProperty{strictNonstandardCardProperty(strictExtensionProperty, "", "address-property-value", "", "")}
			},
		},
		{
			name: "ungrouped-name-matches-any-group", data: `<C:prop name="` + strictExtensionGroupedProperty + `"/>`,
			want: func(string, string) []strictExtensionExpectedProperty {
				return strictNonstandardCardExtensionGroupProperties("")
			},
		},
		{
			name: "exact-group-one", data: `<C:prop name="` + strictExtensionGroupOne + "." + strictExtensionGroupedProperty + `"/>`,
			want: func(string, string) []strictExtensionExpectedProperty {
				return strictNonstandardCardExtensionGroupProperties(strictExtensionGroupOne)
			},
		},
		{
			name: "exact-group-two", data: `<C:prop name="` + strictExtensionGroupTwo + "." + strictExtensionGroupedProperty + `"/>`,
			want: func(string, string) []strictExtensionExpectedProperty {
				return strictNonstandardCardExtensionGroupProperties(strictExtensionGroupTwo)
			},
		},
		{
			name: "exact-group-case-insensitive", data: `<C:prop name="` + strings.ToLower(strictExtensionGroupOne+"."+strictExtensionGroupedProperty) + `"/>`,
			want: func(string, string) []strictExtensionExpectedProperty {
				return strictNonstandardCardExtensionGroupProperties(strictExtensionGroupOne)
			},
		},
		{
			name: "standard-name-matches-any-group", data: `<C:prop name="TEL"/>`,
			want: func(version, _ string) []strictExtensionExpectedProperty {
				return strictNonstandardCardTelProperties(version, "")
			},
		},
		{
			name: "standard-exact-group", data: `<C:prop name="` + strictExtensionGroupOne + `.TEL"/>`,
			want: func(version, _ string) []strictExtensionExpectedProperty {
				return strictNonstandardCardTelProperties(version, strictExtensionGroupOne)
			},
		},
		{
			name: "novalue-preserves-group-and-parameters", data: `<C:prop name="` + strictExtensionGroupOne + "." + strictExtensionGroupedProperty + `" novalue="yes"/>`,
			want: func(string, string) []strictExtensionExpectedProperty {
				properties := strictNonstandardCardExtensionGroupProperties(strictExtensionGroupOne)
				properties[0].Value = ""
				return properties
			},
		},
		{
			name: "standard-property-control", data: `<C:prop name="FN"/>`,
			want: func(string, string) []strictExtensionExpectedProperty {
				return []strictExtensionExpectedProperty{strictNonstandardCardProperty("FN", "", "Extension Selection", "", "")}
			},
		},
	}
}

func strictNonstandardCardReportBody(report, data, path, uid, version string) []byte {
	href := path
	if !strings.HasPrefix(href, "/") {
		href = "/" + href
	}
	property := `<D:prop><D:getetag/><C:address-data content-type="text/vcard" version="` + version + `">` + data + `</C:address-data></D:prop>`
	if report == "addressbook-multiget" {
		return []byte(`<?xml version="1.0" encoding="utf-8"?><C:addressbook-multiget xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:carddav">` + property + `<D:href>` + xmlEsc(href) + `</D:href></C:addressbook-multiget>`)
	}
	filter := `<C:filter><C:prop-filter name="UID"><C:text-match>` + xmlEsc(uid) + `</C:text-match></C:prop-filter></C:filter>`
	return []byte(`<?xml version="1.0" encoding="utf-8"?><C:addressbook-query xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:carddav">` + property + filter + `</C:addressbook-query>`)
}

func strictNonstandardAddressDataVersions(ctx context.Context, t *harness.T, addressbook string) ([]string, error) {
	response, err := strictReportPropfind(ctx, t, addressbook, false, `<C:supported-address-data xmlns:C="urn:ietf:params:xml:ns:carddav"/>`)
	if err != nil {
		return nil, err
	}
	property := strictXMLProperty(response, carddavNamespace, "supported-address-data", 200)
	if property == nil {
		if strictXMLProperty(response, carddavNamespace, "supported-address-data", 404) != nil {
			return []string{"3.0"}, nil
		}
		return nil, fmt.Errorf("supported-address-data propstat missing")
	}
	advertised := map[string]bool{}
	for _, dataType := range strictXMLChildren(property, carddavNamespace, "address-data-type") {
		contentType := strictXMLAttr(dataType, "", "content-type")
		if contentType == "" {
			contentType = "text/vcard"
		}
		mediaType, _, err := mime.ParseMediaType(contentType)
		if err != nil {
			return nil, fmt.Errorf("supported-address-data content-type %q: %w", contentType, err)
		}
		version := strictXMLAttr(dataType, "", "version")
		if version == "" {
			version = "3.0"
		}
		if strings.EqualFold(mediaType, "text/vcard") && (version == "3.0" || version == "4.0") {
			advertised[version] = true
		}
	}
	var versions []string
	for _, version := range []string{"3.0", "4.0"} {
		if advertised[version] {
			versions = append(versions, version)
		}
	}
	if len(versions) == 0 {
		return nil, fmt.Errorf("address book advertises no supported vCard 3.0/4.0 format: %w", fixtures.ErrUnsupported)
	}
	return versions, nil
}

func strictNonstandardCardVerifyFull(t *harness.T, label string, body []byte, version, uid string) bool {
	valid := strictExtensionExpectComplete(t, label, body, strictNonstandardCardFullProperties(version, uid))
	if count := strictExtensionComponentCount(body, "VCARD"); count != 1 {
		t.Errorf("%s: VCARD count = %d, want 1", label, count)
		valid = false
	}
	return valid
}

func strictRunNonstandardCardDAV(ctx context.Context, t *harness.T) error {
	addressbook := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.AddressbookHome, "strict-nonstandard-carddav"), "/")
	resp, err := t.Fixtures.Request(ctx, "MKCOL", addressbook, dav.MkcolAddressbookBody("strict-nonstandard-carddav"), nil)
	if err != nil {
		return err
	}
	if resp.Status == 403 || resp.Status == 405 || resp.Status == 501 {
		return fmt.Errorf("address book non-standard fixture returned HTTP %d: %w", resp.Status, fixtures.ErrUnsupported)
	}
	if resp.Status != 201 {
		return fmt.Errorf("address book non-standard MKCOL returned HTTP %d", resp.Status)
	}
	t.Fixtures.Track(addressbook)
	versions, err := strictNonstandardAddressDataVersions(ctx, t, addressbook)
	if err != nil {
		return err
	}
	for _, version := range versions {
		uid := fmt.Sprintf("urn:caldavtest:card:%s:%x", strings.ReplaceAll(version, ".", ""), t.Fixtures.RNG().Uint64())
		path := fixtures.JoinPath(addressbook, "extensions-"+strings.ReplaceAll(version, ".", "")+".vcf")
		contentType := strictExtensionVCard3MediaType
		if version == "4.0" {
			contentType = strictExtensionVCard4MediaType
		}
		stored, err := strictExtensionPutAccept(ctx, t, path, contentType, "text/vcard; version="+version, strictNonstandardCardBody(version, uid), "CardDAV "+version+" non-standard storage")
		if err != nil {
			return err
		}
		strictNonstandardCardVerifyFull(t, "CardDAV "+version+" non-standard storage GET", stored, version, uid)
		for _, report := range []string{"addressbook-query", "addressbook-multiget"} {
			depth := "1"
			if report == "addressbook-multiget" {
				depth = "0"
			}
			for _, selection := range strictNonstandardCardSelections() {
				label := "CardDAV " + version + " " + report + " " + selection.name
				body, err := strictExtensionReport(ctx, t, addressbook, strictNonstandardCardReportBody(report, selection.data, path, uid, version), path, carddavNamespace, strictExtensionAddressDataLocal, depth, label)
				if err != nil {
					return err
				}
				if selection.full {
					strictNonstandardCardVerifyFull(t, label, body, version, uid)
				} else {
					strictExtensionExpectProperties(t, label, body, selection.want(version, uid), true)
				}
			}
		}
	}
	return nil
}

func registerStrictNonstandardCardDAV(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-nonstandard-carddav",
		Cases: []harness.Case{
			{
				ID: "19d.31b-carddav-nonstandard-selection", Group: "strict-nonstandard-carddav", Kind: harness.Positive,
				Requires: []string{"addressbook"}, RequiresFunc: abRequired,
				Run: strictRunNonstandardCardDAV,
			},
		},
	})
}
