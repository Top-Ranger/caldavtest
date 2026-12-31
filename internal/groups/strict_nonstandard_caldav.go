package groups

import (
	"context"
	"fmt"
	"strings"

	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

const strictExtensionEventParameter = strictExtensionParameter + "-EVENT"

type strictNonstandardCalendarSelection struct {
	name string
	data string
	full bool
	want func(string) []strictExtensionExpectedProperty
}

func strictNonstandardCalendarBody(uid string) []byte {
	return []byte("BEGIN:VCALENDAR\r\n" +
		"VERSION:2.0\r\n" +
		"PRODID:-//caldavtest//EN\r\n" +
		strictExtensionProperty + ":calendar-property-value\r\n" +
		strictExtensionParameter + ";X-CALDAVTEST-META=calendar-parameter-metadata:calendar-parameter-value\r\n" +
		"BEGIN:VEVENT\r\n" +
		"UID:" + uid + "\r\n" +
		"DTSTAMP:20260101T000000Z\r\n" +
		"DTSTART:20260601T100000Z\r\n" +
		"DTEND:20260601T110000Z\r\n" +
		"SUMMARY:Extension selection\r\n" +
		strictExtensionEventParameter + ";X-CALDAVTEST-META=event-parameter-metadata:event-parameter-value\r\n" +
		"END:VEVENT\r\n" +
		"BEGIN:" + strictExtensionComponent + "\r\n" +
		strictExtensionComponentProperty + ";X-CALDAVTEST-META=component-parameter-metadata:component-property-value\r\n" +
		"END:" + strictExtensionComponent + "\r\n" +
		"END:VCALENDAR\r\n")
}

func strictNonstandardCalendarPath(component string) []string {
	if component == "VCALENDAR" {
		return []string{"VCALENDAR"}
	}
	return []string{"VCALENDAR", component}
}

func strictNonstandardCalendarFullProperties(uid string) []strictExtensionExpectedProperty {
	return []strictExtensionExpectedProperty{
		{Path: strictNonstandardCalendarPath("VCALENDAR"), Name: "VERSION", Value: "2.0"},
		{Path: strictNonstandardCalendarPath("VCALENDAR"), Name: "PRODID", Value: "-//caldavtest//EN"},
		{Path: strictNonstandardCalendarPath("VCALENDAR"), Name: strictExtensionProperty, Value: "calendar-property-value"},
		{Path: strictNonstandardCalendarPath("VCALENDAR"), Name: strictExtensionParameter, Value: "calendar-parameter-value", Parameter: "X-CALDAVTEST-META", ParameterValue: "calendar-parameter-metadata"},
		{Path: strictNonstandardCalendarPath("VEVENT"), Name: "UID", Value: uid},
		{Path: strictNonstandardCalendarPath("VEVENT"), Name: "DTSTAMP", Value: "20260101T000000Z"},
		{Path: strictNonstandardCalendarPath("VEVENT"), Name: "DTSTART", Value: "20260601T100000Z"},
		{Path: strictNonstandardCalendarPath("VEVENT"), Name: "DTEND", Value: "20260601T110000Z"},
		{Path: strictNonstandardCalendarPath("VEVENT"), Name: "SUMMARY", Value: "Extension selection"},
		{Path: strictNonstandardCalendarPath("VEVENT"), Name: strictExtensionEventParameter, Value: "event-parameter-value", Parameter: "X-CALDAVTEST-META", ParameterValue: "event-parameter-metadata"},
		{Path: strictNonstandardCalendarPath(strictExtensionComponent), Name: strictExtensionComponentProperty, Value: "component-property-value", Parameter: "X-CALDAVTEST-META", ParameterValue: "component-parameter-metadata"},
	}
}

func strictNonstandardCalendarSelections() []strictNonstandardCalendarSelection {
	componentSelection := `<C:comp name="VCALENDAR"><C:prop name="VERSION"/><C:comp name="` + strictExtensionComponent + `"/></C:comp>`
	propertySelection := `<C:comp name="VCALENDAR"><C:prop name="VERSION"/><C:prop name="` + strictExtensionProperty + `"/><C:prop name="` + strictExtensionParameter + `"/><C:comp name="VEVENT"><C:prop name="` + strictExtensionEventParameter + `"/></C:comp><C:comp name="` + strictExtensionComponent + `"><C:prop name="` + strictExtensionComponentProperty + `"/></C:comp></C:comp>`
	novalueSelection := `<C:comp name="VCALENDAR"><C:prop name="VERSION"/><C:comp name="` + strictExtensionComponent + `"><C:prop name="` + strictExtensionComponentProperty + `" novalue="yes"/></C:comp></C:comp>`
	standardSelection := `<C:comp name="VCALENDAR"><C:prop name="VERSION"/><C:comp name="VEVENT"><C:prop name="SUMMARY"/></C:comp></C:comp>`
	return []strictNonstandardCalendarSelection{
		{name: "default-full", full: true, want: strictNonstandardCalendarFullProperties},
		{name: "explicit-allprop-allcomp", data: `<C:comp name="VCALENDAR"><C:allprop/><C:allcomp/></C:comp>`, full: true, want: strictNonstandardCalendarFullProperties},
		{
			name: "x-component", data: componentSelection,
			want: func(string) []strictExtensionExpectedProperty {
				return []strictExtensionExpectedProperty{
					{Path: strictNonstandardCalendarPath("VCALENDAR"), Name: "VERSION", Value: "2.0"},
					{Path: strictNonstandardCalendarPath(strictExtensionComponent), Name: strictExtensionComponentProperty, Value: "component-property-value", Parameter: "X-CALDAVTEST-META", ParameterValue: "component-parameter-metadata"},
				}
			},
		},
		{
			name: "x-properties-and-parameters", data: propertySelection,
			want: func(string) []strictExtensionExpectedProperty {
				return []strictExtensionExpectedProperty{
					{Path: strictNonstandardCalendarPath("VCALENDAR"), Name: "VERSION", Value: "2.0"},
					{Path: strictNonstandardCalendarPath("VCALENDAR"), Name: strictExtensionProperty, Value: "calendar-property-value"},
					{Path: strictNonstandardCalendarPath("VCALENDAR"), Name: strictExtensionParameter, Value: "calendar-parameter-value", Parameter: "X-CALDAVTEST-META", ParameterValue: "calendar-parameter-metadata"},
					{Path: strictNonstandardCalendarPath("VEVENT"), Name: strictExtensionEventParameter, Value: "event-parameter-value", Parameter: "X-CALDAVTEST-META", ParameterValue: "event-parameter-metadata"},
					{Path: strictNonstandardCalendarPath(strictExtensionComponent), Name: strictExtensionComponentProperty, Value: "component-property-value", Parameter: "X-CALDAVTEST-META", ParameterValue: "component-parameter-metadata"},
				}
			},
		},
		{
			name: "novalue-preserves-parameters", data: novalueSelection,
			want: func(string) []strictExtensionExpectedProperty {
				return []strictExtensionExpectedProperty{
					{Path: strictNonstandardCalendarPath("VCALENDAR"), Name: "VERSION", Value: "2.0"},
					{Path: strictNonstandardCalendarPath(strictExtensionComponent), Name: strictExtensionComponentProperty, Value: "", Parameter: "X-CALDAVTEST-META", ParameterValue: "component-parameter-metadata"},
				}
			},
		},
		{
			name: "standard-property-control", data: standardSelection,
			want: func(string) []strictExtensionExpectedProperty {
				return []strictExtensionExpectedProperty{
					{Path: strictNonstandardCalendarPath("VCALENDAR"), Name: "VERSION", Value: "2.0"},
					{Path: strictNonstandardCalendarPath("VEVENT"), Name: "SUMMARY", Value: "Extension selection"},
				}
			},
		},
	}
}

func strictNonstandardCalendarReportBody(report, data, path, uid string) []byte {
	href := path
	if !strings.HasPrefix(href, "/") {
		href = "/" + href
	}
	property := `<D:prop><D:getetag/><C:calendar-data>` + data + `</C:calendar-data></D:prop>`
	if report == "calendar-multiget" {
		return []byte(`<?xml version="1.0" encoding="utf-8"?><C:calendar-multiget xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav">` + property + `<D:href>` + xmlEsc(href) + `</D:href></C:calendar-multiget>`)
	}
	filter := `<C:filter><C:comp-filter name="VCALENDAR"><C:comp-filter name="VEVENT"><C:prop-filter name="UID"><C:text-match collation="i;octet">` + xmlEsc(uid) + `</C:text-match></C:prop-filter></C:comp-filter></C:comp-filter></C:filter>`
	return []byte(`<?xml version="1.0" encoding="utf-8"?><C:calendar-query xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav">` + property + filter + `</C:calendar-query>`)
}

func strictNonstandardCalendarVerifyFull(t *harness.T, label string, body []byte, uid string) bool {
	valid := strictExtensionExpectComplete(t, label, body, strictNonstandardCalendarFullProperties(uid))
	for _, component := range []string{"VCALENDAR", "VEVENT", strictExtensionComponent} {
		if count := strictExtensionComponentCount(body, component); count != 1 {
			t.Errorf("%s: component %s count = %d, want 1", label, component, count)
			valid = false
		}
	}
	return valid
}

func strictRunNonstandardCalendar(ctx context.Context, t *harness.T) error {
	calendar := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.CalendarHome, "strict-nonstandard-calendar"), "/")
	if err := t.Fixtures.MKCALENDAR(ctx, calendar, "strict-nonstandard-calendar", "VEVENT", strictExtensionComponent); err != nil {
		return err
	}
	uid := fmt.Sprintf("strict-nonstandard-calendar-%x@caldavtest.local", t.Fixtures.RNG().Uint64())
	path := fixtures.JoinPath(calendar, "extensions.ics")
	stored, err := strictExtensionPut(ctx, t, path, strictExtensionCalendarMediaType, strictNonstandardCalendarBody(uid), "CalDAV non-standard storage")
	if err != nil {
		return err
	}
	strictNonstandardCalendarVerifyFull(t, "CalDAV non-standard storage GET", stored, uid)
	for _, report := range []string{"calendar-query", "calendar-multiget"} {
		depth := "1"
		if report == "calendar-multiget" {
			depth = ""
		}
		for _, selection := range strictNonstandardCalendarSelections() {
			label := report + " " + selection.name
			body, err := strictExtensionReport(ctx, t, calendar, strictNonstandardCalendarReportBody(report, selection.data, path, uid), path, caldavNamespace, strictExtensionCalendarDataLocal, depth, label)
			if err != nil {
				return err
			}
			if selection.full {
				strictNonstandardCalendarVerifyFull(t, label, body, uid)
			} else {
				strictExtensionExpectProperties(t, label, body, selection.want(uid), true)
			}
		}
	}
	return nil
}

func registerStrictNonstandard(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-nonstandard",
		Cases: []harness.Case{
			{
				ID: "19d.31a-caldav-nonstandard-selection", Group: "strict-nonstandard", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: strictRunNonstandardCalendar,
			},
		},
	})
}
