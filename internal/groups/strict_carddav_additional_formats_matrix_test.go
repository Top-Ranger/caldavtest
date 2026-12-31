package groups

import (
	"reflect"
	"strings"
	"testing"

	"caldavtest/internal/harness"
)

func strictCardAdditionalCheckWire(t *testing.T, fake *strictCardAdditionalFake) {
	t.Helper()
	fake.mu.Lock()
	requests := append([]strictCardAdditionalFakeRequest(nil), fake.requests...)
	fake.mu.Unlock()
	type source struct {
		path string
		uid  string
	}
	sources := map[string]source{}
	puts := 0
	propfinds := 0
	for _, request := range requests {
		switch request.Method {
		case "PUT":
			format, ok := fake.format(request.ContentType, "")
			if !ok {
				t.Errorf("PUT %s Content-Type %q is not advertised", request.Path, request.ContentType)
				continue
			}
			uid := strictCardAdditionalFakeUID(format, []byte(request.Body))
			if uid == "" || !strictCardAdditionalVerify(&harness.T{}, "wire PUT", []byte(request.Body), format, uid) {
				t.Errorf("PUT %s has invalid native %s data", request.Path, strictCardAdditionalKey(format))
			}
			sources[strictCardDataFormatKey(format.MediaType, format.Version)] = source{path: request.Path, uid: uid}
			puts++
		case "PROPFIND":
			if strings.Contains(request.Body, "supported-address-data") {
				propfinds++
				if request.Depth != "0" {
					t.Errorf("supported-address-data PROPFIND Depth = %q, want 0", request.Depth)
				}
			}
		}
	}
	if puts != 3 || propfinds != 1 || len(sources) != 3 {
		t.Fatalf("wire PUT/PROPFIND/sources = %d/%d/%d, want 3/1/3", puts, propfinds, len(sources))
	}
	formats := strictCardAdditionalFormats()
	keys := []string{
		strictCardDataFormatKey(formats[0].MediaType, formats[0].Version),
		strictCardDataFormatKey(formats[1].MediaType, formats[1].Version),
		strictCardDataFormatKey(formats[2].MediaType, formats[2].Version),
	}
	pairs := []struct {
		source int
		target strictCardDataFormat
	}{
		{source: 0, target: formats[2]},
		{source: 1, target: formats[2]},
		{source: 2, target: formats[0]},
		{source: 2, target: formats[1]},
		{source: 2, target: formats[2]},
	}
	gets := 0
	reports := 0
	for _, request := range requests {
		if request.Method == "GET" && request.Accept != "" {
			if gets >= len(pairs) {
				t.Errorf("unexpected extra operation GET %s", request.Path)
				continue
			}
			pair := pairs[gets]
			origin := sources[keys[pair.source]]
			if request.Path != origin.path || request.Accept != strictCardAdditionalContentType(pair.target) {
				t.Errorf("GET %d path/Accept = %s/%q, want %s/%q", gets, request.Path, request.Accept, origin.path, strictCardAdditionalContentType(pair.target))
			}
			gets++
		}
		if request.Method != "REPORT" {
			continue
		}
		if reports >= len(pairs)*2 {
			t.Errorf("unexpected extra REPORT %s", request.Path)
			continue
		}
		pair := pairs[reports/2]
		origin := sources[keys[pair.source]]
		multiget := reports%2 == 1
		wantDepth := "1"
		if multiget {
			wantDepth = "0"
		}
		if request.Depth != wantDepth || request.Accept != strictCardAdditionalContentType(pair.target) || request.ContentType != "application/xml; charset=utf-8" {
			t.Errorf("REPORT %d Depth/Accept/Content-Type = %q/%q/%q, want %q/%q/application xml", reports, request.Depth, request.Accept, request.ContentType, wantDepth, strictCardAdditionalContentType(pair.target))
		}
		root, err := strictParseXML([]byte(request.Body))
		if err != nil {
			t.Errorf("REPORT %d body is malformed: %v", reports, err)
			reports++
			continue
		}
		data := strictXMLDescendant(root, carddavNamespace, "address-data")
		if data == nil || strictXMLAttr(data, "", "content-type") != pair.target.MediaType || strictXMLAttr(data, "", "version") != pair.target.Version {
			t.Errorf("REPORT %d requested address-data metadata does not match %s", reports, strictCardAdditionalKey(pair.target))
		}
		if multiget {
			hrefs := strictXMLChildren(root, davNamespace, "href")
			if len(hrefs) != 1 || strictXMLText(hrefs[0]) != origin.path {
				t.Errorf("REPORT %d multiget hrefs = %v, want %s", reports, hrefs, origin.path)
			}
		} else {
			match := strictXMLDescendant(root, carddavNamespace, "text-match")
			if match == nil || strictXMLText(match) != origin.uid {
				t.Errorf("REPORT %d query UID does not match %q", reports, origin.uid)
			}
		}
		reports++
	}
	if gets != len(pairs) || reports != len(pairs)*2 {
		t.Errorf("wire operation GET/REPORT = %d/%d, want %d/%d", gets, reports, len(pairs), len(pairs)*2)
	}
}

func TestStrictCardAdditionalMatrix(t *testing.T) {
	defaultFormats := strictCardAdditionalFormats()
	xcardOnly := []strictCardDataFormat{{MediaType: strictXCardConversionMediaType, Version: "4.0"}}
	mixedUnknown := []strictCardDataFormat{{MediaType: "text/vcard", Version: "4.0"}, {MediaType: strictXCardConversionMediaType, Version: "4.0"}, {MediaType: "application/x-vendor", Version: "1"}}
	textOnly := []strictCardDataFormat{{MediaType: "text/vcard", Version: "3.0"}, {MediaType: "text/vcard", Version: "4.0"}}
	unknownOnly := []strictCardDataFormat{{MediaType: "application/x-vendor", Version: "1"}}
	fullCounters := map[string]int{"DELETE": 4, "GET": 9, "MKCOL": 1, "PROPFIND": 1, "PUT": 3, "REPORT": 10, "total": 28}
	skipCounters := map[string]int{"DELETE": 1, "GET": 1, "MKCOL": 1, "PROPFIND": 1, "total": 4}
	earlyFaultCounters := map[string]int{"DELETE": 4, "GET": 5, "MKCOL": 1, "PROPFIND": 1, "PUT": 3, "total": 14}
	reportFaultCounters := map[string]int{"DELETE": 4, "GET": 5, "MKCOL": 1, "PROPFIND": 1, "PUT": 3, "REPORT": 1, "total": 15}
	for _, probe := range []struct {
		name     string
		formats  []strictCardDataFormat
		fault    string
		setup    func(*strictCardAdditionalFake)
		want     harness.Status
		detail   string
		counters map[string]int
		wire     bool
	}{
		{name: "default all conversions succeed", formats: defaultFormats, want: harness.StatusPass, detail: "ran 5 pairs, reduced 0 pairs, and left 4", counters: fullCounters, wire: true},
		{name: "explicit cross format refusals", formats: defaultFormats, fault: "refuse-cross", want: harness.StatusPass, detail: "ran 5 pairs, reduced 0 pairs", counters: fullCounters},
		{name: "default metadata omitted", formats: defaultFormats, fault: "", setup: func(fake *strictCardAdditionalFake) { fake.omitDefault = true }, want: harness.StatusPass, detail: "ran 5 pairs, reduced 0 pairs", counters: fullCounters},
		{name: "xCard only", formats: xcardOnly, want: harness.StatusPass, detail: "ran 1 pairs, reduced 0 pairs, and left 0", counters: map[string]int{"DELETE": 2, "GET": 3, "MKCOL": 1, "PROPFIND": 1, "PUT": 1, "REPORT": 2, "total": 10}},
		{name: "unknown vendor format reduced", formats: mixedUnknown, want: harness.StatusPass, detail: "ran 3 pairs, reduced 5 pairs, and left 1", counters: map[string]int{"DELETE": 3, "GET": 6, "MKCOL": 1, "PROPFIND": 1, "PUT": 2, "REPORT": 6, "total": 19}},
		{name: "cross origin same format REPORT reduced", formats: defaultFormats, fault: "cross-origin-same-report", want: harness.StatusPass, detail: "ran 4 pairs, reduced 1 pairs, and left 4", counters: map[string]int{"DELETE": 4, "GET": 9, "MKCOL": 1, "PROPFIND": 1, "PUT": 3, "REPORT": 9, "total": 27}},
		{name: "text only unsupported", formats: textOnly, want: harness.StatusSkip, detail: "no additional advertised format", counters: skipCounters},
		{name: "unknown only unsupported", formats: unknownOnly, want: harness.StatusSkip, detail: "no additional advertised format", counters: skipCounters},
		{name: "absent property defaults to text unsupported", formats: defaultFormats, setup: func(fake *strictCardAdditionalFake) { fake.propertyPresent = false }, want: harness.StatusSkip, detail: "no additional advertised format", counters: skipCounters},
		{name: "reject xCard storage", formats: defaultFormats, fault: "reject-xcard-storage", want: harness.StatusFail, detail: "advertised storage", counters: map[string]int{"DELETE": 4, "GET": 4, "MKCOL": 1, "PROPFIND": 1, "PUT": 3, "total": 13}},
		{name: "same format GET refusal", formats: defaultFormats, fault: "same-get-refusal", want: harness.StatusFail, detail: "want 200 or an explicit cross-format refusal", counters: map[string]int{"DELETE": 4, "GET": 9, "MKCOL": 1, "PROPFIND": 1, "PUT": 3, "REPORT": 8, "total": 26}},
		{name: "same format REPORT refusal", formats: defaultFormats, fault: "same-report-refusal", want: harness.StatusFail, detail: "want 207 or an explicit cross-format refusal", counters: map[string]int{"DELETE": 4, "GET": 9, "MKCOL": 1, "PROPFIND": 1, "PUT": 3, "REPORT": 9, "total": 27}},
		{name: "wrong refusal precondition", formats: defaultFormats, fault: "wrong-refusal", want: harness.StatusFail, detail: "want 200 or an explicit cross-format refusal", counters: earlyFaultCounters},
		{name: "conversion drops property", formats: defaultFormats, fault: "drop-property", want: harness.StatusFail, detail: "differs from the equivalent address-data semantics", counters: earlyFaultCounters},
		{name: "conversion changes value", formats: defaultFormats, fault: "change-value", want: harness.StatusFail, detail: "differs from the equivalent address-data semantics", counters: earlyFaultCounters},
		{name: "text conversion drops property", formats: defaultFormats, fault: "text-drop-property", want: harness.StatusFail, detail: "returned property count = 6, want exactly 7", counters: map[string]int{"DELETE": 4, "GET": 7, "MKCOL": 1, "PROPFIND": 1, "PUT": 3, "REPORT": 4, "total": 20}},
		{name: "metadata mismatch", formats: defaultFormats, fault: "metadata", want: harness.StatusFail, detail: "media type", counters: earlyFaultCounters},
		{name: "silent fallback", formats: defaultFormats, fault: "silent-fallback", want: harness.StatusFail, detail: "malformed xCard XML", counters: earlyFaultCounters},
		{name: "REPORT conversion changes value", formats: defaultFormats, fault: "report-change-value", want: harness.StatusFail, detail: "differs from the equivalent address-data semantics", counters: reportFaultCounters},
		{name: "REPORT missing response", formats: defaultFormats, fault: "report-missing", want: harness.StatusFail, detail: "response count = 0", counters: reportFaultCounters},
		{name: "REPORT duplicate response", formats: defaultFormats, fault: "report-duplicate", want: harness.StatusFail, detail: "response count = 2", counters: reportFaultCounters},
		{name: "cleanup teardown failure", formats: defaultFormats, fault: "cleanup-teardown", want: harness.StatusError, detail: "teardown:", counters: map[string]int{"DELETE": 4, "GET": 8, "MKCOL": 1, "PROPFIND": 1, "PUT": 3, "REPORT": 10, "total": 27}},
	} {
		t.Run(probe.name, func(t *testing.T) {
			t.Parallel()
			var setup []func(*strictCardAdditionalFake)
			if probe.setup != nil {
				setup = append(setup, probe.setup)
			}
			fake, items := runStrictCardAdditionalFakeCase(t, probe.formats, probe.fault, setup...)
			if len(items) != 1 || items[0].Status != probe.want || probe.detail != "" && !strings.Contains(items[0].Detail, probe.detail) {
				t.Fatalf("additional format result = %+v, want %s containing %q", items, probe.want, probe.detail)
			}
			counters := strictCardAdditionalFakeCounters(fake)
			t.Logf("counters: %v", counters)
			if probe.counters != nil && !reflect.DeepEqual(counters, probe.counters) {
				t.Errorf("counters = %v, want %v", counters, probe.counters)
			}
			if probe.wire {
				strictCardAdditionalCheckWire(t, fake)
			}
			if probe.fault == "cleanup-teardown" {
				fake.mu.Lock()
				addressbooks := len(fake.addressbooks)
				objects := len(fake.objects)
				if addressbooks != 1 || objects != 0 {
					fake.mu.Unlock()
					t.Fatalf("cleanup fault residual addressbooks/objects = %d/%d, want 1/0", addressbooks, objects)
				}
				fake.addressbooks = map[string]bool{}
				fake.objects = map[string]strictCardAdditionalStored{}
				fake.mu.Unlock()
			}
			strictCardAdditionalFakeClean(t, fake)
		})
	}
}
