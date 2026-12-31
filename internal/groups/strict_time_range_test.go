package groups

import (
	"testing"
	"time"

	"caldavtest/internal/harness"
)

func TestStrictOpenEndedTimeRangeEndToEnd(t *testing.T) {
	for _, probe := range []struct {
		name        string
		mode        string
		absolute    bool
		want        harness.Status
		wantReports int
	}{
		{name: "compliant", want: harness.StatusPass, wantReports: 7},
		{name: "absolute href and CDATA variations", absolute: true, want: harness.StatusPass, wantReports: 7},
		{name: "one-sided ranges rejected", mode: "require-both", want: harness.StatusError, wantReports: 1},
		{name: "start attribute ignored", mode: "ignore-start", want: harness.StatusFail, wantReports: 7},
		{name: "end attribute ignored", mode: "ignore-end", want: harness.StatusFail, wantReports: 7},
	} {
		t.Run(probe.name, func(t *testing.T) {
			fake, items := runStrictFiltersFakeCase(t, "19d.27a-open-ended-time-range", func(fake *strictFiltersFake) {
				fake.openEndedMode = probe.mode
				fake.absoluteHrefs = probe.absolute
				fake.cdata = probe.absolute
			})
			if len(items) != 1 || items[0].Status != probe.want {
				t.Fatalf("open-ended time-range result = %+v, want %s", items, probe.want)
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if fake.reports != probe.wantReports {
				t.Fatalf("reports = %d, want %d", fake.reports, probe.wantReports)
			}
			if len(fake.calendars) != 0 || len(fake.objects) != 0 {
				t.Fatalf("open-ended fixtures leaked: calendars=%v objects=%v", fake.calendars, fake.objects)
			}
		})
	}
}

func TestStrictFakeTimeRangeBoundaries(t *testing.T) {
	for _, probe := range []struct {
		name      string
		xml       string
		wantStart string
		wantEnd   string
		wantError bool
	}{
		{name: "start only", xml: `<C:time-range xmlns:C="urn:ietf:params:xml:ns:caldav" start="20260601T100000Z"/>`, wantStart: "20260601T100000Z", wantEnd: "99991231T235959Z"},
		{name: "end only", xml: `<C:time-range xmlns:C="urn:ietf:params:xml:ns:caldav" end="20260601T110000Z"/>`, wantStart: "00010101T000000Z", wantEnd: "20260601T110000Z"},
		{name: "two sided", xml: `<C:time-range xmlns:C="urn:ietf:params:xml:ns:caldav" start="20260601T100000Z" end="20260601T110000Z"/>`, wantStart: "20260601T100000Z", wantEnd: "20260601T110000Z"},
		{name: "missing both", xml: `<C:time-range xmlns:C="urn:ietf:params:xml:ns:caldav"/>`, wantError: true},
		{name: "equal endpoints", xml: `<C:time-range xmlns:C="urn:ietf:params:xml:ns:caldav" start="20260601T100000Z" end="20260601T100000Z"/>`, wantError: true},
		{name: "floating value", xml: `<C:time-range xmlns:C="urn:ietf:params:xml:ns:caldav" start="20260601T100000"/>`, wantError: true},
	} {
		t.Run(probe.name, func(t *testing.T) {
			root, err := strictParseXML([]byte(probe.xml))
			if err != nil {
				t.Fatal(err)
			}
			start, end, err := strictFakeTimeRange(root, "")
			if probe.wantError {
				if err == nil {
					t.Fatal("invalid time-range was accepted")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if start.Format("20060102T150405Z") != probe.wantStart || end.Format("20060102T150405Z") != probe.wantEnd {
				t.Fatalf("range = %s/%s, want %s/%s", start.Format("20060102T150405Z"), end.Format("20060102T150405Z"), probe.wantStart, probe.wantEnd)
			}
		})
	}
}

func TestStrictFakeTimeRangeUsesUTC(t *testing.T) {
	root, err := strictParseXML([]byte(`<C:time-range xmlns:C="urn:ietf:params:xml:ns:caldav" start="20260601T100000Z"/>`))
	if err != nil {
		t.Fatal(err)
	}
	start, _, err := strictFakeTimeRange(root, "")
	if err != nil {
		t.Fatal(err)
	}
	if start.Location() != time.UTC {
		t.Fatalf("start location = %s, want UTC", start.Location())
	}
}
