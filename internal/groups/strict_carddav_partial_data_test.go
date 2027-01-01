package groups

import (
	"context"
	"net/http/httptest"
	"reflect"
	"sort"
	"strings"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

func runStrictPartialCardFakeCase(t *testing.T, setup func(*strictNonstandardCardFake), fault string, whitespace bool) (*strictNonstandardCardFake, []harness.Result) {
	t.Helper()
	fake := newStrictNonstandardCardFake()
	if setup != nil {
		setup(fake)
	}
	fake.fault = fault
	fake.whitespace = whitespace
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	cl, err := client.New(config.ClientConfig{Server: srv.URL, User: "alice", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	features := &discovery.Features{
		DAVTokens: map[string]bool{"addressbook": true}, HasAddressbook: true,
		AddressbookHome: "/addressbooks/", AddressbookHomeSet: []string{"/addressbooks/"},
	}
	results := &harness.Results{}
	runner := harness.New(harness.Options{Client: cl, Features: features, Results: results, Seed: 34, FixturePrefixes: []string{"/addressbooks/"}})
	registerStrictPartialCardDAV(runner)
	runner.RunSelected(context.Background(), []string{"19e.5-carddav-partial-address-data"})
	return fake, results.Snapshot()
}

func strictPartialReferenceActual(property strictExtensionContentProperty, novalue bool) string {
	value := property.Value
	if novalue {
		value = ""
	}
	parameters := make([]string, 0, len(property.Parameters))
	for name, parameterValue := range property.Parameters {
		parameters = append(parameters, strings.ToUpper(name)+"="+parameterValue)
	}
	sort.Strings(parameters)
	return strings.ToUpper(property.Group) + "." + property.Name + "\x00" + value + "\x00" + strings.Join(parameters, ";")
}

func strictPartialReferenceExpected(property strictExtensionExpectedProperty) string {
	parameter := ""
	if property.Parameter != "" {
		parameter = strings.ToUpper(property.Parameter) + "=" + property.ParameterValue
	}
	return strings.ToUpper(property.Group) + "." + strings.ToUpper(property.Name) + "\x00" + property.Value + "\x00" + parameter
}

func strictPartialReferenceSelect(properties []strictExtensionContentProperty, selection strictPartialCardSelection) ([]string, error) {
	root, err := strictParseXML([]byte(`<C:address-data xmlns:C="urn:ietf:params:xml:ns:carddav">` + selection.data + `</C:address-data>`))
	if err != nil {
		return nil, err
	}
	var selected []string
	for _, property := range properties {
		include := selection.full || len(root.Children) == 0
		novalue := false
		for _, selector := range root.Children {
			if selector.Name.Space != carddavNamespace {
				continue
			}
			switch selector.Name.Local {
			case "allprop":
				include = true
			case "prop":
				requested := strings.ToUpper(strings.TrimSpace(strictXMLAttr(selector, "", "name")))
				group := ""
				name := requested
				if dot := strings.Index(requested, "."); dot >= 0 {
					group = requested[:dot]
					name = requested[dot+1:]
				}
				if property.Name == name && (group == "" || property.Group == group) {
					include = true
					novalue = novalue || strings.EqualFold(strictXMLAttr(selector, "", "novalue"), "yes")
				}
			}
		}
		if include {
			selected = append(selected, strictPartialReferenceActual(property, novalue))
		}
	}
	sort.Strings(selected)
	return selected, nil
}

func TestStrictPartialCardSelectionReference(t *testing.T) {
	for _, version := range []string{"3.0", "4.0"} {
		uid := "urn:caldavtest:partial:reference-" + version
		properties := strictExtensionContentProperties(strictNonstandardCardBody(version, uid))
		for _, selection := range strictPartialCardSelections() {
			t.Run(version+"/"+selection.name, func(t *testing.T) {
				want, err := strictPartialReferenceSelect(properties, selection)
				if err != nil {
					t.Fatal(err)
				}
				expected := selection.want(version, uid)
				got := make([]string, 0, len(expected))
				for _, property := range expected {
					got = append(got, strictPartialReferenceExpected(property))
				}
				sort.Strings(got)
				if !reflect.DeepEqual(got, want) {
					t.Errorf("selection expectation = %q, independent evaluation = %q", got, want)
				}
			})
		}
	}
}

func TestStrictPartialCardSemanticComparison(t *testing.T) {
	const version = "4.0"
	const uid = "urn:caldavtest:partial:semantic"
	fn := []strictExtensionExpectedProperty{strictPartialCardStandardProperty("FN", "Extension Selection")}
	verify := func(body string, want []strictExtensionExpectedProperty, novalue bool) bool {
		return strictPartialCardVerify(&harness.T{}, "test", []byte(body), want, novalue, version, uid)
	}
	metadataOnly := "BEGIN:VCARD\r\nVERSION:4.0\r\nUID:" + uid + "\r\nFN:Extension Selection\r\nEND:VCARD\r\n"
	if !verify(metadataOnly, fn, false) {
		t.Error("selected FN with correct VERSION and UID metadata was rejected")
	}
	for _, body := range []string{
		strings.Replace(metadataOnly, "VERSION:4.0", "VERSION:3.0", 1),
		strings.Replace(metadataOnly, "UID:"+uid, "UID:urn:caldavtest:partial:wrong", 1),
		strings.Replace(metadataOnly, "END:VCARD", "UID:"+uid+"\r\nEND:VCARD", 1),
		strings.Replace(metadataOnly, "END:VCARD", "N:Selection;Extension;;;\r\nEND:VCARD", 1),
		strings.Replace(metadataOnly, "END:VCARD", "TEL:tel:+1-555-0100\r\nEND:VCARD", 1),
		strings.Replace(metadataOnly, "END:VCARD", "X-CALDAVTEST-UNSELECTED:value\r\nEND:VCARD", 1),
	} {
		if verify(body, fn, false) {
			t.Errorf("invalid partial response was accepted: %q", body)
		}
	}
	novalueWant := strictNonstandardCardTelProperties(version, "")
	for index := range novalueWant {
		novalueWant[index].Value = ""
	}
	novalueWant = append(novalueWant, fn...)
	novalueBody := "BEGIN:VCARD\r\nVERSION:4.0\r\nUID:" + uid + "\r\nFN:Extension Selection\r\nTEL;TYPE=VOICE:\r\n" + strictExtensionGroupOne + ".TEL;TYPE=WORK:\r\n" + strictExtensionGroupTwo + ".TEL;TYPE=HOME:\r\nEND:VCARD\r\n"
	if !verify(novalueBody, novalueWant, true) {
		t.Error("valid selected novalue properties were rejected")
	}
	if verify(strings.Replace(novalueBody, "FN:Extension Selection", "FN:", 1), novalueWant, true) {
		t.Error("novalue hid a missing value for a selected property that requires one")
	}
	if verify(strings.Replace(novalueBody, "TEL;TYPE=VOICE:", "TEL;TYPE=VOICE:tel:+1-555-0100", 1), novalueWant, true) {
		t.Error("novalue response leaked a selected value")
	}
	fullBody := strictNonstandardCardBody(version, uid)
	if !strictPartialCardVerify(&harness.T{}, "test", fullBody, strictNonstandardCardFullProperties(version, uid), false, version, uid) {
		t.Error("full response with grouped properties was rejected")
	}
}

func TestStrictPartialCardDAVEndToEnd(t *testing.T) {
	for _, probe := range []struct {
		name       string
		setup      func(*strictNonstandardCardFake)
		fault      string
		whitespace bool
		want       harness.Status
		wantDetail string
		puts       int
		gets       int
		reports    int
	}{
		{name: "compliant both versions", want: harness.StatusPass, puts: 2, gets: 2, reports: 32},
		{name: "folded reordered responses", whitespace: true, want: harness.StatusPass, puts: 2, gets: 2, reports: 32},
		{name: "absent supported address data defaults to three", setup: func(fake *strictNonstandardCardFake) {
			fake.propertyPresent = false
			fake.versions = map[string]bool{"3.0": true}
		}, want: harness.StatusPass, puts: 1, gets: 1, reports: 16},
		{name: "version four only", setup: func(fake *strictNonstandardCardFake) {
			fake.versions = map[string]bool{"4.0": true}
		}, want: harness.StatusPass, puts: 1, gets: 1, reports: 16},
		{name: "full response over-return", fault: "full-over-return", want: harness.StatusFail, wantDetail: "unselected property X-CALDAVTEST-UNREQUESTED", puts: 2, gets: 2, reports: 32},
		{name: "empty selection returns partial data", fault: "empty-selection-partial", want: harness.StatusFail, wantDetail: "missing property", puts: 2, gets: 2, reports: 32},
		{name: "allprop returns partial data", fault: "allprop-partial", want: harness.StatusFail, wantDetail: "missing property", puts: 2, gets: 2, reports: 32},
		{name: "partial response over-return", fault: "over-return", want: harness.StatusFail, wantDetail: "unselected property", puts: 2, gets: 2, reports: 32},
		{name: "partial response under-return", fault: "partial-under-return", want: harness.StatusFail, wantDetail: "missing property", puts: 2, gets: 2, reports: 32},
		{name: "only first selector honored", fault: "first-selector-only", want: harness.StatusFail, wantDetail: "missing property", puts: 2, gets: 2, reports: 32},
		{name: "duplicate selector duplicates output", fault: "duplicate-selection", want: harness.StatusFail, wantDetail: "selected property FN count = 2, want 1", puts: 2, gets: 2, reports: 32},
		{name: "standard names matched case sensitively", fault: "case-sensitive-names", want: harness.StatusFail, wantDetail: "missing property", puts: 2, gets: 2, reports: 32},
		{name: "standard novalue leaks value", fault: "novalue-leak", want: harness.StatusFail, wantDetail: "missing property", puts: 2, gets: 2, reports: 32},
		{name: "standard novalue drops parameters", fault: "novalue-drop-parameters", want: harness.StatusFail, wantDetail: "missing property", puts: 2, gets: 2, reports: 32},
		{name: "standard novalue omits trailing colon", fault: "novalue-no-colon", want: harness.StatusFail, wantDetail: "missing property", puts: 2, gets: 2, reports: 32},
		{name: "dropped extension", fault: "drop-extension", want: harness.StatusFail, wantDetail: "missing property", puts: 2, gets: 2, reports: 32},
		{name: "dropped parameter", fault: "drop-parameter", want: harness.StatusFail, wantDetail: "missing property", puts: 2, gets: 2, reports: 32},
		{name: "rejected storage", fault: "reject-storage", want: harness.StatusFail, wantDetail: "PUT returned HTTP 403", puts: 1, gets: 0, reports: 0},
	} {
		t.Run(probe.name, func(t *testing.T) {
			fake, items := runStrictPartialCardFakeCase(t, probe.setup, probe.fault, probe.whitespace)
			if len(items) != 1 || items[0].Status != probe.want || probe.wantDetail != "" && !strings.Contains(items[0].Detail, probe.wantDetail) {
				t.Fatalf("partial CardDAV result = %+v, want %s containing %q", items, probe.want, probe.wantDetail)
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if fake.puts != probe.puts || fake.gets != probe.gets || fake.reports != probe.reports {
				t.Errorf("PUT/GET/REPORT counts = %d/%d/%d, want %d/%d/%d", fake.puts, fake.gets, fake.reports, probe.puts, probe.gets, probe.reports)
			}
			if fake.depthErrors != 0 {
				t.Errorf("REPORT Depth errors = %d, want 0", fake.depthErrors)
			}
			if len(fake.addressbooks) != 0 || len(fake.objects) != 0 {
				t.Errorf("partial CardDAV fixtures leaked: addressbooks=%v objects=%v", fake.addressbooks, fake.objects)
			}
		})
	}
}
