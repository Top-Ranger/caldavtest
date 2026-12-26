package groups

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

func runStrictCardConversionNegativeFakeCase(t *testing.T, setup func(*strictCardConversionFake), fault string, whitespace bool) (*strictCardConversionFake, []harness.Result) {
	t.Helper()
	fake := newStrictCardConversionFake()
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
	registerStrictCardConversionNegative(runner)
	runner.RunSelected(context.Background(), []string{"19e.4-carddav-conversion-rejection"})
	return fake, results.Snapshot()
}

func TestStrictCardConversionNegativeCandidates(t *testing.T) {
	uid := "urn:caldavtest:unadvertised:reference"
	for _, probe := range []struct {
		name     string
		formats  []strictCardDataFormat
		wantType string
		wantVer  string
		wantNone bool
	}{
		{name: "version four unadvertised", formats: []strictCardDataFormat{{MediaType: "text/vcard", Version: "3.0"}}, wantType: "text/vcard", wantVer: "4.0"},
		{name: "version three unadvertised", formats: []strictCardDataFormat{{MediaType: "text/vcard", Version: "4.0"}}, wantType: "text/vcard", wantVer: "3.0"},
		{name: "xCard unadvertised", formats: []strictCardDataFormat{{MediaType: "text/vcard", Version: "3.0"}, {MediaType: "text/vcard", Version: "4.0"}}, wantType: "application/vcard+xml", wantVer: "4.0"},
		{name: "vCard unadvertised with only xCard advertised", formats: []strictCardDataFormat{{MediaType: "application/vcard+xml", Version: "4.0"}}, wantType: "text/vcard", wantVer: "3.0"},
		{name: "all fixture formats advertised", formats: []strictCardDataFormat{{MediaType: "text/vcard", Version: "3.0"}, {MediaType: "text/vcard", Version: "4.0"}, {MediaType: "application/vcard+xml", Version: "4.0"}}, wantNone: true},
		{name: "xCard advertised with default version", formats: []strictCardDataFormat{{MediaType: "text/vcard", Version: "3.0"}, {MediaType: "text/vcard", Version: "4.0"}, {MediaType: "application/vcard+xml", Version: "3.0"}}, wantNone: true},
	} {
		t.Run(probe.name, func(t *testing.T) {
			candidate := strictCardSelectUnadvertised(probe.formats, uid)
			if probe.wantNone {
				if candidate != nil {
					t.Fatalf("candidate = %+v, want none", candidate)
				}
				return
			}
			if candidate == nil || candidate.Format.MediaType != probe.wantType || candidate.Format.Version != probe.wantVer {
				t.Fatalf("candidate = %+v, want %s %s", candidate, probe.wantType, probe.wantVer)
			}
			if candidate.Format.MediaType == "application/vcard+xml" && !strictTestConversionXCardValid(candidate.Body) {
				t.Errorf("xCard candidate is not valid RFC 6351 fixture data")
			}
			if candidate.Format.MediaType == "text/vcard" && strictTestConversionVersion(candidate.Body) != candidate.Format.Version {
				t.Errorf("vCard candidate VERSION does not match its format")
			}
		})
	}
}

func TestStrictCardConversionDataLeakClassification(t *testing.T) {
	for _, probe := range []struct {
		name string
		xml  string
		want bool
	}{
		{name: "ordinary precondition", xml: `<D:error xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:carddav"><C:supported-address-data/></D:error>`},
		{name: "description text is not address data", xml: `<D:error xmlns:D="DAV:"><D:responsedescription>BEGIN:VCARD conversion failed</D:responsedescription></D:error>`},
		{name: "CardDAV address data", xml: `<D:error xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:carddav"><C:address-data/></D:error>`, want: true},
		{name: "xCard data", xml: `<D:error xmlns:D="DAV:" xmlns:V="urn:ietf:params:xml:ns:vcard-4.0"><V:vcards/></D:error>`, want: true},
	} {
		t.Run(probe.name, func(t *testing.T) {
			root, err := strictParseXML([]byte(probe.xml))
			if err != nil {
				t.Fatal(err)
			}
			if got := strictCardConversionDataLeak(root); got != probe.want {
				t.Errorf("data leak = %v, want %v", got, probe.want)
			}
		})
	}
}

func TestStrictCardConversionNegativeEndToEnd(t *testing.T) {
	for _, probe := range []struct {
		name       string
		setup      func(*strictCardConversionFake)
		fault      string
		whitespace bool
		counts     string
		want       harness.Status
		wantDetail string
	}{
		{name: "successful conversions and unadvertised rejection", want: harness.StatusPass, wantDetail: "conversion succeeded"},
		{name: "whitespace and response variations", whitespace: true, want: harness.StatusPass},
		{name: "absent property defaults to version three", setup: func(fake *strictCardConversionFake) {
			fake.propertyPresent = false
			fake.versions = map[string]bool{"3.0": true}
		}, counts: "single", want: harness.StatusPass},
		{name: "version three only", setup: func(fake *strictCardConversionFake) {
			fake.versions = map[string]bool{"3.0": true}
		}, counts: "single", want: harness.StatusPass, wantDetail: "fewer than two"},
		{name: "version four only", setup: func(fake *strictCardConversionFake) {
			fake.versions = map[string]bool{"4.0": true}
		}, counts: "single", want: harness.StatusPass, wantDetail: "fewer than two"},
		{name: "all candidate formats advertised", setup: func(fake *strictCardConversionFake) {
			fake.xcardAdvertised = true
		}, counts: "no-candidate", want: harness.StatusPass, wantDetail: "all supported fixture formats are advertised"},
		{name: "xCard only advertisement", setup: func(fake *strictCardConversionFake) {
			fake.versions = map[string]bool{}
			fake.xcardAdvertised = true
		}, counts: "no-vcard", want: harness.StatusPass, wantDetail: "no advertised vCard source fixture available"},
		{name: "explicit conversion refusals", fault: "refuse-cross", want: harness.StatusPass, wantDetail: "verified per-href CARDDAV:supported-address-data-conversion"},
		{name: "wrong conversion precondition", fault: "wrong-refusal", want: harness.StatusFail, wantDetail: "supported-address-data-conversion"},
		{name: "conversion refusal data leak", fault: "refusal-leak", want: harness.StatusFail, wantDetail: "returned address data"},
		{name: "per-href 200 conversion refusal", fault: "conversion-href-200", want: harness.StatusFail, wantDetail: "per-href status"},
		{name: "same-version control refusal", fault: "same-version-refusal", want: harness.StatusFail, wantDetail: "want 200 or an explicit"},
		{name: "GET silent conversion fallback", fault: "ignore-get-conversion", want: harness.StatusFail, wantDetail: "media type version"},
		{name: "REPORT silent conversion fallback", fault: "ignore-report-conversion", want: harness.StatusFail, wantDetail: "address-data version"},
		{name: "unadvertised PUT accepted", fault: "unadvertised-accepted", want: harness.StatusFail, wantDetail: "accepted an unadvertised input format"},
		{name: "unadvertised rejection returns 207", fault: "unadvertised-207", want: harness.StatusFail, wantDetail: "accepted an unadvertised input format"},
		{name: "wrong unadvertised precondition", fault: "unadvertised-wrong-precondition", want: harness.StatusFail, wantDetail: "missing direct child CARDDAV:supported-address-data"},
		{name: "unadvertised rejection data leak", fault: "unadvertised-leak", want: harness.StatusFail, wantDetail: "rejection returned address data"},
		{name: "rejected unadvertised object stored", fault: "unadvertised-stored", want: harness.StatusFail, wantDetail: "rejected object may have been stored"},
	} {
		t.Run(probe.name, func(t *testing.T) {
			fake, items := runStrictCardConversionNegativeFakeCase(t, probe.setup, probe.fault, probe.whitespace)
			if len(items) != 1 || items[0].Status != probe.want || probe.wantDetail != "" && !strings.Contains(items[0].Detail, probe.wantDetail) {
				t.Fatalf("CardDAV negative conversion result = %+v, want %s containing %q", items, probe.want, probe.wantDetail)
			}
			wantPuts, wantGets, wantReports := 3, 4, 10
			switch probe.counts {
			case "single":
				wantPuts, wantGets, wantReports = 2, 1, 4
			case "no-candidate":
				wantPuts, wantGets, wantReports = 2, 4, 8
			case "no-vcard":
				wantPuts, wantGets, wantReports = 1, 0, 0
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if fake.puts != wantPuts || fake.gets != wantGets || fake.reports != wantReports {
				t.Errorf("request counts PUT/GET/REPORT = %d/%d/%d, want %d/%d/%d", fake.puts, fake.gets, fake.reports, wantPuts, wantGets, wantReports)
			}
			if fake.depthErrors != 0 {
				t.Errorf("REPORT Depth errors = %d, want 0", fake.depthErrors)
			}
			if len(fake.addressbooks) != 0 || len(fake.objects) != 0 {
				t.Errorf("CardDAV negative conversion fixtures leaked: addressbooks=%v objects=%v", fake.addressbooks, fake.objects)
			}
		})
	}
}
