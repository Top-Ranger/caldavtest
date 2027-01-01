package groups

import (
	"context"
	"fmt"
	"strings"

	"caldavtest/internal/dav"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

const (
	strictOptionalComponent         = "X-CALDAVTEST-FILTER-COMPONENT"
	strictOptionalComponentProperty = "X-CALDAVTEST-FILTER-COMPONENT-PROPERTY"
	strictOptionalProperty          = "X-CALDAVTEST-FILTER-PROPERTY"
	strictOptionalParameter         = "X-CALDAVTEST-FILTER-PARAMETER"
)

type strictOptionalFilterProfile struct {
	kind          string
	element       string
	name          string
	suffix        string
	filter        string
	controlFilter string
	extensionBody []byte
	controlBody   []byte
	preserved     func([]byte) bool
}

type strictOptionalFilterFixture struct {
	calendar  string
	extension string
	control   string
}

func strictOptionalEvent(uid, summaryLine, extraProperty string) []byte {
	extra := ""
	if extraProperty != "" {
		extra = extraProperty + "\r\n"
	}
	return []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//caldavtest//EN\r\nBEGIN:VEVENT\r\nUID:" + uid + "\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260601T100000Z\r\nDTEND:20260601T110000Z\r\n" + summaryLine + "\r\n" + extra + "END:VEVENT\r\nEND:VCALENDAR\r\n")
}

func strictOptionalComponentBody() []byte {
	return []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//caldavtest//EN\r\nBEGIN:" + strictOptionalComponent + "\r\n" + strictOptionalComponentProperty + ":Present\r\nEND:" + strictOptionalComponent + "\r\nEND:VCALENDAR\r\n")
}

func strictOptionalFilterProfiles(t *harness.T) []strictOptionalFilterProfile {
	uid := func(kind string) string {
		return fmt.Sprintf("strict-optional-%s-%x@caldavtest.local", kind, t.Fixtures.RNG().Uint64())
	}
	return []strictOptionalFilterProfile{
		{
			kind: "component", element: "comp-filter", name: strictOptionalComponent, suffix: "strict-optional-component",
			filter:        `<C:comp-filter name="VCALENDAR"><C:comp-filter name="` + strictOptionalComponent + `"/></C:comp-filter>`,
			controlFilter: `<C:comp-filter name="VCALENDAR"><C:comp-filter name="VEVENT"/></C:comp-filter>`,
			extensionBody: strictOptionalComponentBody(), controlBody: strictOptionalEvent(uid("component-control"), "SUMMARY:Control", ""),
			preserved: func(body []byte) bool {
				for _, property := range strictICalProperties(body, strictOptionalComponentProperty) {
					if strings.EqualFold(property.Component, strictOptionalComponent) {
						return true
					}
				}
				return false
			},
		},
		{
			kind: "property", element: "prop-filter", name: strictOptionalProperty, suffix: "strict-optional-property",
			filter:        `<C:comp-filter name="VCALENDAR"><C:comp-filter name="VEVENT"><C:prop-filter name="` + strictOptionalProperty + `"/></C:comp-filter></C:comp-filter>`,
			controlFilter: `<C:comp-filter name="VCALENDAR"><C:comp-filter name="VEVENT"><C:prop-filter name="SUMMARY"/></C:comp-filter></C:comp-filter>`,
			extensionBody: strictOptionalEvent(uid("property"), "SUMMARY:Extension", strictOptionalProperty+":Present"), controlBody: strictOptionalEvent(uid("property-control"), "SUMMARY:Control", ""),
			preserved: func(body []byte) bool {
				for _, property := range strictICalProperties(body, strictOptionalProperty) {
					if strings.EqualFold(property.Component, "VEVENT") {
						return true
					}
				}
				return false
			},
		},
		{
			kind: "parameter", element: "param-filter", name: strictOptionalParameter, suffix: "strict-optional-parameter",
			filter:        `<C:comp-filter name="VCALENDAR"><C:comp-filter name="VEVENT"><C:prop-filter name="SUMMARY"><C:param-filter name="` + strictOptionalParameter + `"/></C:prop-filter></C:comp-filter></C:comp-filter>`,
			controlFilter: `<C:comp-filter name="VCALENDAR"><C:comp-filter name="VEVENT"><C:prop-filter name="SUMMARY"/></C:comp-filter></C:comp-filter>`,
			extensionBody: strictOptionalEvent(uid("parameter"), "SUMMARY;"+strictOptionalParameter+"=Present:Extension", ""), controlBody: strictOptionalEvent(uid("parameter-control"), "SUMMARY:Control", ""),
			preserved: func(body []byte) bool {
				for _, property := range strictICalProperties(body, "SUMMARY") {
					if strings.EqualFold(property.Component, "VEVENT") {
						_, ok := property.Parameters[strictOptionalParameter]
						return ok
					}
				}
				return false
			},
		},
	}
}

func strictCreateOptionalFilterFixture(ctx context.Context, t *harness.T, profile strictOptionalFilterProfile) (*strictOptionalFilterFixture, error) {
	calendar := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.CalendarHome, profile.suffix), "/")
	components := []string{"VEVENT"}
	if profile.kind == "component" {
		components = append(components, strictOptionalComponent)
	}
	if err := t.Fixtures.MKCALENDAR(ctx, calendar, profile.suffix, components...); err != nil {
		return nil, err
	}
	fixture := &strictOptionalFilterFixture{
		calendar:  calendar,
		extension: fixtures.JoinPath(calendar, "extension.ics"),
		control:   fixtures.JoinPath(calendar, "control.ics"),
	}
	for _, object := range []struct {
		path      string
		body      []byte
		preserved bool
	}{
		{path: fixture.extension, body: profile.extensionBody, preserved: true},
		{path: fixture.control, body: profile.controlBody},
	} {
		t.Fixtures.Track(object.path)
		resp, err := t.Fixtures.Request(ctx, "PUT", object.path, object.body, map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
		if err != nil {
			return nil, err
		}
		if resp.Status != 200 && resp.Status != 201 && resp.Status != 204 {
			return nil, fmt.Errorf("required non-standard %s storage PUT returned HTTP %d", profile.kind, resp.Status)
		}
		if object.preserved {
			stored, err := t.Fixtures.GET(ctx, object.path)
			if err != nil {
				return nil, err
			}
			if stored.Status != 200 {
				return nil, fmt.Errorf("required non-standard %s storage GET returned HTTP %d", profile.kind, stored.Status)
			}
			if !profile.preserved(stored.Body) {
				return nil, fmt.Errorf("required non-standard %s data was not preserved", profile.kind)
			}
		}
	}
	return fixture, nil
}

func strictNoteOptionalUnsupportedFilter(t *harness.T, body []byte, profile strictOptionalFilterProfile) {
	root, err := strictParseXML(body)
	if err != nil {
		return
	}
	precondition := strictXMLDescendant(root, caldavNamespace, "supported-filter")
	if precondition == nil {
		return
	}
	if len(precondition.Children) == 0 {
		t.Notef("SHOULD: supported-filter omitted the unsupported %s filter", profile.kind)
		return
	}
	for _, child := range precondition.Children {
		if child.Name.Space == caldavNamespace && child.Name.Local == profile.element && strings.EqualFold(strictXMLAttr(child, "", "name"), profile.name) {
			return
		}
	}
	t.Notef("SHOULD: supported-filter did not identify the unsupported %s filter %s", profile.kind, profile.name)
}

func strictExpectNoReportResponses(t *harness.T, label string, body []byte) {
	root, err := strictParseXML(body)
	if err != nil {
		return
	}
	if strictXMLDescendant(root, davNamespace, "response") != nil {
		t.Errorf("%s: rejection contained an unfiltered DAV:response", label)
	}
}

func strictRunOptionalFilterProfile(ctx context.Context, t *harness.T, profile strictOptionalFilterProfile) error {
	fixture, err := strictCreateOptionalFilterFixture(ctx, t, profile)
	if err != nil {
		return err
	}
	label := "optional " + profile.kind + " filter"
	controlWant := []string{"/" + fixture.extension, "/" + fixture.control}
	if profile.kind == "component" {
		controlWant = []string{"/" + fixture.control}
	}
	if _, err := strictCalendarQueryResponses(ctx, t, fixture.calendar, label+" standard control", dav.CalendarQueryBody(profile.controlFilter), controlWant); err != nil {
		return err
	}
	resp, err := t.Fixtures.Request(ctx, "REPORT", fixture.calendar, dav.CalendarQueryBody(profile.filter), map[string]string{"Depth": "1"})
	if err != nil {
		return err
	}
	switch resp.Status {
	case 403, 409:
		strictExpectErrorIn(t, label+" rejection", resp, caldavNamespace, "supported-filter", 403, 409)
		strictNoteOptionalUnsupportedFilter(t, resp.Body, profile)
		strictExpectNoReportResponses(t, label+" rejection", resp.Body)
	case 207:
		_, exact, err := strictCalendarQueryResponseDocument(t, label+" supported profile", resp.Body, []string{"/" + fixture.extension})
		if err != nil {
			return err
		}
		if exact {
			t.Notef("server supports the optional %s filter; rejection variant not applicable", profile.kind)
		}
	default:
		t.Errorf("%s: REPORT returned HTTP %d, want 207 for a supported filter or 403/409 with supported-filter", label, resp.Status)
	}
	return nil
}

func strictOptionalFilterCase() harness.Case {
	return harness.Case{
		ID: "19d.10-optional-nonstandard-filters", Group: "strict-filters", Kind: harness.Negative,
		Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
		Run: func(ctx context.Context, t *harness.T) error {
			for _, profile := range strictOptionalFilterProfiles(t) {
				if err := strictRunOptionalFilterProfile(ctx, t, profile); err != nil {
					return err
				}
			}
			return nil
		},
	}
}
