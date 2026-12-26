package groups

import (
	"context"
	"fmt"
	"strings"

	"caldavtest/internal/dav"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

func strictCollationCalendarProbes(includeUnicode bool) []strictCollationProbe {
	probes := []strictCollationProbe{
		{name: "ascii-substring-multiple", collation: strictCollationASCII, values: []string{"CaseTest Event", "CaseTest Other"}, query: "casetest", wantMatch: true},
		{name: "ascii-non-ascii-negative", collation: strictCollationASCII, values: []string{"Äpfel"}, query: "äPFEL"},
		{name: "octet-substring-exact", collation: strictCollationOctet, values: []string{"CaseTest Event"}, query: "CaseTest", wantMatch: true},
		{name: "octet-case-negative", collation: strictCollationOctet, values: []string{"CaseTest Event"}, query: "casetest"},
		{name: "octet-decomposition-negative", collation: strictCollationOctet, values: []string{"Ä"}, query: "A\u0308"},
		{name: "default-absent-ascii", values: []string{"CaseTest Event"}, query: "casetest", wantMatch: true},
		{name: "default-absent-non-ascii-negative", values: []string{"Äpfel"}, query: "äPFEL"},
		{name: "default-explicit-ascii", collation: strictCollationDefault, values: []string{"CaseTest Event"}, query: "casetest", wantMatch: true},
		{name: "default-explicit-non-ascii-negative", collation: strictCollationDefault, values: []string{"Äpfel"}, query: "äPFEL"},
	}
	if includeUnicode {
		probes = append(probes,
			strictCollationProbe{name: "unicode-simple-casefold", collation: strictCollationUnicode, values: []string{"Äpfel"}, query: "äPFEL", wantMatch: true},
			strictCollationProbe{name: "unicode-recursive-decomposition", collation: strictCollationUnicode, values: []string{"Ä"}, query: "A\u0308", wantMatch: true},
			strictCollationProbe{name: "unicode-titlecase-01c5", collation: strictCollationUnicode, values: []string{"Ǆ"}, query: "ǅ", wantMatch: true, cdata: true},
			strictCollationProbe{name: "unicode-titlecase-01c6", collation: strictCollationUnicode, values: []string{"Ǆ"}, query: "ǆ", wantMatch: true},
			strictCollationProbe{name: "unicode-decomposed-negative", collation: strictCollationUnicode, values: []string{"Ǆ"}, query: "Dz\u030c"},
			strictCollationProbe{name: "unicode-decomposed-upper-negative", collation: strictCollationUnicode, values: []string{"Ǆ"}, query: "DZ\u030c"},
		)
	}
	return probes
}

func strictCollationCalendarBody(uid, summary string) []byte {
	return []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//caldavtest//EN\r\nBEGIN:VEVENT\r\nUID:" + uid + "\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260601T100000Z\r\nDTEND:20260601T110000Z\r\nSUMMARY:" + summary + "\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n")
}

func strictCollationCalendarQuery(collation, query string, cdata bool) []byte {
	filter := `<C:comp-filter name="VCALENDAR"><C:comp-filter name="VEVENT"><C:prop-filter name="SUMMARY"><C:text-match` + strictCollationAttribute(collation) + `>` + strictCollationXMLText(query, cdata) + `</C:text-match></C:prop-filter></C:comp-filter></C:comp-filter>`
	return dav.CalendarQueryBody(filter)
}

func strictRunCollationCalendarProbe(ctx context.Context, t *harness.T, calendar string, probeIndex int, probe strictCollationProbe) error {
	marker := strictCollationMarker("cc", probeIndex)
	paths := make([]string, 0, len(probe.values))
	summaries := make([]string, 0, len(probe.values))
	for valueIndex, value := range probe.values {
		summary := strictCollationValue(marker, value)
		uid := fmt.Sprintf("strict-collation-cal-%02d-%02d-%x@caldavtest.local", probeIndex, valueIndex, t.Fixtures.RNG().Uint64())
		path := fixtures.JoinPath(calendar, fmt.Sprintf("probe-%02d-%02d.ics", probeIndex, valueIndex))
		if _, err := strictExtensionPut(ctx, t, path, strictExtensionCalendarMediaType, strictCollationCalendarBody(uid, summary), "CalDAV collation fixture "+probe.name); err != nil {
			return err
		}
		paths = append(paths, path)
		summaries = append(summaries, summary)
	}
	if !probe.wantMatch {
		for i, path := range paths {
			label := probe.name + " exact-octet control"
			body := strictCollationCalendarQuery(strictCollationOctet, summaries[i], false)
			if _, err := strictCollationReport(ctx, t, calendar, body, []string{path}, label); err != nil {
				return err
			}
		}
	}
	query := strictCollationValue(marker, probe.query)
	body := strictCollationCalendarQuery(probe.collation, query, probe.cdata)
	want := []string{}
	if probe.wantMatch {
		want = paths
	}
	_, err := strictCollationReport(ctx, t, calendar, body, want, "CalDAV collation "+probe.name)
	return err
}

func strictRunCollationCalendar(ctx context.Context, t *harness.T) error {
	calendar := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.CalendarHome, "strict-collations-caldav"), "/")
	if err := t.Fixtures.MKCALENDAR(ctx, calendar, "strict-collations-caldav", "VEVENT"); err != nil {
		return err
	}
	collations, err := strictCollationSet(ctx, t, calendar, caldavNamespace, "CalDAV collations")
	if err != nil {
		return err
	}
	strictCollationRequire(t, "CalDAV collations", collations, strictCollationASCII, strictCollationOctet)
	includeUnicode := collations[strictCollationUnicode]
	if !includeUnicode {
		t.Notef("optional CalDAV i;unicode-casemap vectors skipped: collation is not advertised")
	}
	for i, probe := range strictCollationCalendarProbes(includeUnicode) {
		if err := strictRunCollationCalendarProbe(ctx, t, calendar, i, probe); err != nil {
			return err
		}
	}
	return nil
}

func registerStrictCollationCalendar(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-collations-caldav",
		Cases: []harness.Case{
			{
				ID: "19d.32a-caldav-mandatory-collations", Group: "strict-collations-caldav", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: strictRunCollationCalendar,
			},
		},
	})
}
