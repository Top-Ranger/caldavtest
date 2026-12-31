package groups

import (
	"context"
	"fmt"
	"strings"

	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

type strictPartialCardSelection struct {
	name    string
	data    string
	full    bool
	novalue bool
	want    func(string, string) []strictExtensionExpectedProperty
}

func strictPartialCardStandardProperty(name, value string) strictExtensionExpectedProperty {
	return strictNonstandardCardProperty(name, "", value, "", "")
}

func strictPartialCardSelections() []strictPartialCardSelection {
	fn := func(string, string) []strictExtensionExpectedProperty {
		return []strictExtensionExpectedProperty{strictPartialCardStandardProperty("FN", "Extension Selection")}
	}
	return []strictPartialCardSelection{
		{name: "empty-selection", full: true, want: strictNonstandardCardFullProperties},
		{name: "explicit-allprop", data: `<C:allprop/>`, full: true, want: strictNonstandardCardFullProperties},
		{name: "standard-single", data: `<C:prop name="FN"/>`, want: fn},
		{
			name: "standard-multiple", data: `<C:prop name="FN"/><C:prop name="N"/><C:prop name="UID"/>`,
			want: func(_, uid string) []strictExtensionExpectedProperty {
				return []strictExtensionExpectedProperty{
					strictPartialCardStandardProperty("FN", "Extension Selection"),
					strictPartialCardStandardProperty("N", "Selection;Extension;;;"),
					strictPartialCardStandardProperty("UID", uid),
				}
			},
		},
		{name: "duplicate-selector", data: `<C:prop name="FN"/><C:prop name="FN"/>`, want: fn},
		{name: "standard-name-case", data: `<C:prop name="fN"/>`, want: fn},
		{name: "standard-explicit-value", data: `<C:prop name="FN" novalue="no"/>`, want: fn},
		{
			name: "standard-novalue", data: `<C:prop name="TEL" novalue="yes"/>`, novalue: true,
			want: func(version, _ string) []strictExtensionExpectedProperty {
				properties := strictNonstandardCardTelProperties(version, "")
				for i := range properties {
					properties[i].Value = ""
				}
				return properties
			},
		},
	}
}

func strictPartialCardVerify(t *harness.T, label string, body []byte, want []strictExtensionExpectedProperty, novalue bool) bool {
	valid := strictExtensionExpectProperties(t, label, body, want, true)
	begins := strictExtensionComponentCount(body, "VCARD")
	ends := 0
	for _, line := range ical.Unfold(string(body)) {
		if strings.EqualFold(strings.TrimSpace(line), "END:VCARD") {
			ends++
		}
	}
	if begins != 1 || ends != 1 {
		t.Errorf("%s: VCARD BEGIN/END count = %d/%d, want 1/1", label, begins, ends)
		valid = false
	}
	if novalue {
		for _, property := range strictExtensionContentProperties(body) {
			if !strings.HasSuffix(property.Raw, ":") {
				t.Errorf("%s: novalue property %s does not end at its trailing colon: %q", label, property.Name, property.Raw)
				valid = false
			}
		}
	}
	return valid
}

func strictRunPartialCardDAV(ctx context.Context, t *harness.T) error {
	addressbook, err := strictCardReportCreateAddressbook(ctx, t, "strict-carddav-partial-data")
	if err != nil {
		return err
	}
	versions, err := strictNonstandardAddressDataVersions(ctx, t, addressbook)
	if err != nil {
		return err
	}
	for _, version := range versions {
		uid := fmt.Sprintf("urn:caldavtest:partial:%x", t.Fixtures.RNG().Uint64())
		path := fixtures.JoinPath(addressbook, "partial-"+strings.ReplaceAll(version, ".", "")+".vcf")
		contentType := strictExtensionVCard3MediaType
		if version == "4.0" {
			contentType = strictExtensionVCard4MediaType
		}
		stored, err := strictExtensionPutAccept(ctx, t, path, contentType, "text/vcard; version="+version, strictNonstandardCardBody(version, uid), "CardDAV "+version+" partial selection storage")
		if err != nil {
			return err
		}
		strictPartialCardVerify(t, "CardDAV "+version+" partial selection storage GET", stored, strictNonstandardCardFullProperties(version, uid), false)
		for _, report := range []string{"addressbook-query", "addressbook-multiget"} {
			depth := "1"
			if report == "addressbook-multiget" {
				depth = "0"
			}
			for _, selection := range strictPartialCardSelections() {
				label := "CardDAV " + version + " " + report + " " + selection.name
				body, err := strictExtensionReport(ctx, t, addressbook, strictNonstandardCardReportBody(report, selection.data, path, uid, version), path, carddavNamespace, strictExtensionAddressDataLocal, depth, label)
				if err != nil {
					return err
				}
				strictPartialCardVerify(t, label, body, selection.want(version, uid), selection.novalue)
			}
		}
	}
	return nil
}

func registerStrictPartialCardDAV(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-carddav-partial-data",
		Cases: []harness.Case{
			{
				ID: "19e.5-carddav-partial-address-data", Group: "strict-carddav-partial-data", Kind: harness.Positive,
				Requires: []string{"addressbook"}, RequiresFunc: abRequired,
				Run: strictRunPartialCardDAV,
			},
		},
	})
}
