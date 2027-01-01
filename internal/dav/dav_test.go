package dav

import (
	"encoding/xml"
	"strings"
	"testing"
)

const sampleMultistatus = `<?xml version="1.0" encoding="utf-8"?>
<D:multistatus xmlns:D="DAV:">
  <D:response>
    <D:href>/cal/</D:href>
    <D:propstat>
      <D:prop><D:resourcetype><D:collection/></D:resourcetype></D:prop>
      <D:status>HTTP/1.1 200 OK</D:status>
    </D:propstat>
  </D:response>
  <D:response>
    <D:href>/cal/event1.ics</D:href>
    <D:propstat>
      <D:prop><D:getetag>"abc123"</D:getetag></D:prop>
      <D:status>HTTP/1.1 200 OK</D:status>
    </D:propstat>
    <D:propstat>
      <D:prop><D:unknown/></D:prop>
      <D:status>HTTP/1.1 404 Not Found</D:status>
    </D:propstat>
  </D:response>
</D:multistatus>`

func TestParseMultistatus(t *testing.T) {
	ms, err := ParseMultistatus([]byte(sampleMultistatus))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(ms.Responses) != 2 {
		t.Fatalf("responses = %d, want 2", len(ms.Responses))
	}
	if ms.Responses[0].Href != "/cal/" {
		t.Errorf("href = %q", ms.Responses[0].Href)
	}
	if len(ms.Responses[1].Propstats) != 2 {
		t.Fatalf("propstats = %d, want 2", len(ms.Responses[1].Propstats))
	}
	if !strings.Contains(ms.Responses[1].Propstats[1].Status, "404") {
		t.Errorf("second propstat status = %q", ms.Responses[1].Propstats[1].Status)
	}
}

func TestParseMultistatusInvalid(t *testing.T) {
	for _, body := range []string{
		"not xml",
		"",
		"   ",
		`<D:multistatus xmlns:D="DAV:"><D:response></D:multistatus>`,
		`<D:multistatus xmlns:D="DAV:"/><D:multistatus xmlns:D="DAV:"/>`,
		`outside<D:multistatus xmlns:D="DAV:"/>`,
		`<D:multistatus xmlns:D="DAV:"/>outside`,
		`<X:multistatus xmlns:X="urn:example:not-dav"/>`,
	} {
		if _, err := ParseMultistatus([]byte(body)); err == nil {
			t.Errorf("expected error for invalid XML %q", body)
		}
	}
}

func TestParseMultistatusIgnoresForeignCoreNames(t *testing.T) {
	ms, err := ParseMultistatus([]byte(`<D:multistatus xmlns:D="DAV:" xmlns:X="urn:example:foreign"><X:response><X:href>/wrong</X:href></X:response><D:response><D:href>/right</D:href><X:propstat><X:prop><X:displayname>wrong</X:displayname></X:prop><X:status>HTTP/1.1 200 OK</X:status></X:propstat><D:propstat><D:prop><D:displayname>right</D:displayname></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`))
	if err != nil {
		t.Fatal(err)
	}
	if len(ms.Responses) != 1 || ms.Responses[0].Href != "/right" || len(ms.Responses[0].Propstats) != 1 {
		t.Fatalf("foreign core elements were unmarshalled: %+v", ms.Responses)
	}
	names := ms.Responses[0].Propstats[0].Prop.ChildNames
	if len(names) != 1 || names[0].Space != "DAV:" || names[0].Local != "displayname" {
		t.Fatalf("captured property names = %+v", names)
	}
}

func TestPropRequiresSuccessfulPropstat(t *testing.T) {
	ms, err := ParseMultistatus([]byte(`<D:multistatus xmlns:D="DAV:"><D:response><D:href>/x</D:href><D:propstat><D:prop><D:displayname>not returned</D:displayname></D:prop><D:status>HTTP/1.1 404 Not Found</D:status></D:propstat></D:response></D:multistatus>`))
	if err != nil {
		t.Fatal(err)
	}
	if p := ms.Responses[0].Prop(); p != nil {
		t.Fatalf("Prop returned a failed propstat: %+v", p)
	}
}

func TestStatusCode(t *testing.T) {
	for _, status := range []string{"HTTP/1.1 200 OK", "HTTP/2 207"} {
		if _, err := StatusCode(status); err != nil {
			t.Errorf("StatusCode(%q): %v", status, err)
		}
	}
	for _, status := range []string{"garbage", "HTTP/garbage 200 OK", "HTTP/1.1 20 OK", "HTTP/1.1 2000 OK", "HTTP/1.1 nope"} {
		if _, err := StatusCode(status); err == nil {
			t.Errorf("StatusCode(%q) unexpectedly succeeded", status)
		}
	}
}

func TestPropfindBody(t *testing.T) {
	body := string(PropfindBody(false, "<D:getetag/>", "<D:resourcetype/>"))
	if !strings.Contains(body, "<D:getetag/>") || !strings.Contains(body, "allprop") {
		if strings.Contains(body, "allprop") {
			t.Errorf("prop body should not contain allprop: %s", body)
		}
	}
	all := string(PropfindBody(true))
	if !strings.Contains(all, "<allprop/>") {
		t.Errorf("allprop body malformed: %s", all)
	}
}

func TestFindHrefSuffix(t *testing.T) {
	ms, err := ParseMultistatus([]byte(sampleMultistatus))
	if err != nil {
		t.Fatal(err)
	}
	if ms.FindHrefSuffix("event1.ics") == nil {
		t.Error("FindHrefSuffix did not match event1.ics")
	}
	if ms.FindHrefSuffix("nope.ics") != nil {
		t.Error("FindHrefSuffix matched nonexistent suffix")
	}
}

func TestParseCalendarData(t *testing.T) {
	body := `<?xml version="1.0"?><D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav">
<D:response><D:href>/cal/e.ics</D:href><D:propstat><D:prop>
<C:calendar-data>BEGIN:VCALENDAR
END:VCALENDAR</C:calendar-data>
</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`
	ms, err := ParseMultistatus([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	p := ms.Responses[0].Prop()
	if p == nil || !strings.Contains(p.CalendarData, "BEGIN:VCALENDAR") {
		t.Errorf("calendar-data not parsed: %+v", p)
	}
}

func TestReportBodiesContainNamespaces(t *testing.T) {
	cq := string(CalendarQueryBody(`<C:comp-filter name="VEVENT"/>`))
	if !strings.Contains(cq, "urn:ietf:params:xml:ns:caldav") || !strings.Contains(cq, "comp-filter") {
		t.Errorf("calendar-query body malformed: %s", cq)
	}
	ab := string(AddressbookQueryBody(`<C:prop-filter name="FN"/>`))
	if !strings.Contains(ab, "urn:ietf:params:xml:ns:carddav") {
		t.Errorf("addressbook-query body malformed: %s", ab)
	}
	sc := string(SyncCollectionBody("token123", 10))
	if !strings.Contains(sc, "token123") || !strings.Contains(sc, "nresults>10") {
		t.Errorf("sync-collection body malformed: %s", sc)
	}
	scNoLimit := string(SyncCollectionBody("", 0))
	if strings.Contains(scNoLimit, "limit") {
		t.Errorf("sync-collection without limit should omit it: %s", scNoLimit)
	}
}

func TestMkcalendarBodyWellFormed(t *testing.T) {
	body := MkcalendarBody("my cal", "VEVENT", "VTODO")
	var v any
	if err := xmlUnmarshal(body, &v); err != nil {
		t.Fatalf("MkcalendarBody not well-formed XML: %v\n%s", err, body)
	}
	s := string(body)
	if strings.Count(s, "<C:mkcalendar") != 1 || strings.Count(s, "</C:mkcalendar>") != 1 {
		t.Errorf("mkcalendar root element duplicated: %s", s)
	}
	for _, want := range []string{`C:comp name="VEVENT"`, `C:comp name="VTODO"`, "<D:displayname>my cal</D:displayname>", "<C:calendar/>"} {
		if !strings.Contains(s, want) {
			t.Errorf("body missing %q: %s", want, s)
		}
	}
}

func TestMkcalendarBodyWithoutComponentsOmitsComponentSet(t *testing.T) {
	body := MkcalendarBody("unrestricted")
	var v any
	if err := xmlUnmarshal(body, &v); err != nil {
		t.Fatalf("MkcalendarBody not well-formed XML: %v\n%s", err, body)
	}
	s := string(body)
	if strings.Contains(s, "supported-calendar-component-set") {
		t.Fatalf("unrestricted MkcalendarBody contains a component restriction: %s", s)
	}
	if !strings.Contains(s, "<D:displayname>unrestricted</D:displayname>") || !strings.Contains(s, "<C:calendar/>") {
		t.Fatalf("unrestricted MkcalendarBody lost required calendar properties: %s", s)
	}
}

func TestMkcolAddressbookBodyWellFormed(t *testing.T) {
	var v any
	if err := xmlUnmarshal(MkcolAddressbookBody("desc"), &v); err != nil {
		t.Fatalf("MkcolAddressbookBody not well-formed: %v", err)
	}
}

func xmlUnmarshal(b []byte, v any) error { return xml.Unmarshal(b, v) }

func TestFindHrefIgnoresPercentEncodingAndSlashes(t *testing.T) {
	ms, err := ParseMultistatus([]byte(`<D:multistatus xmlns:D="DAV:"><D:response><D:href>/dav/file/alice%40lab.test/run-1/file.txt</D:href></D:response><D:response><D:href>/dav/file/alice%40lab.test/run-1/</D:href></D:response></D:multistatus>`))
	if err != nil {
		t.Fatal(err)
	}
	if ms.FindHrefSuffix("/dav/file/alice@lab.test/run-1/file.txt") == nil {
		t.Error("escaped @ in response href did not match literal @ in fixture path")
	}
	if ms.Find("/dav/file/alice@lab.test/run-1") == nil {
		t.Error("Find did not match across encoding and trailing slash")
	}
	if ms.FindHrefSuffix("/run-1/other.txt") != nil {
		t.Error("unrelated href matched")
	}
}
