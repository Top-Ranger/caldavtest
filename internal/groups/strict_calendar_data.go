package groups

import (
	"context"
	"fmt"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

const (
	strictCalendarDataTZID      = "Caldavtest-Zone"
	strictCalendarDataOtherTZID = "Caldavtest-Other-Zone"
	strictCalendarDataMediaType = "application/x-caldavtest"
)

type strictCalendarZone struct {
	id        string
	offset    string
	malformed bool
}

type strictCalendarMedia struct {
	contentType string
	version     string
}

type strictCalendarDataProbe struct {
	name         string
	precondition string
	contentType  string
	body         []byte
	baseline     []byte
}

func strictCalendarZoneComponent(zone strictCalendarZone) string {
	offsetTo := ""
	if !zone.malformed {
		offsetTo = "TZOFFSETTO:" + zone.offset + "\r\n"
	}
	return "BEGIN:VTIMEZONE\r\nTZID:" + zone.id + "\r\nBEGIN:STANDARD\r\nDTSTART:19700101T000000\r\nTZOFFSETFROM:" + zone.offset + "\r\n" + offsetTo + "END:STANDARD\r\nEND:VTIMEZONE\r\n"
}

func strictCalendarComponent(component, uid, zoneID string) string {
	dtstart := "DTSTART:20260601T100000Z"
	dtend := "DTEND:20260601T110000Z"
	if zoneID != "" {
		dtstart = "DTSTART;TZID=" + zoneID + ":20260601T100000"
		dtend = "DTEND;TZID=" + zoneID + ":20260601T110000"
	}
	switch component {
	case "VTODO":
		return "BEGIN:VTODO\r\nUID:" + uid + "\r\nDTSTAMP:20260101T000000Z\r\n" + dtstart + "\r\n" + strings.Replace(dtend, "DTEND", "DUE", 1) + "\r\nSUMMARY:Task\r\nEND:VTODO\r\n"
	case "VJOURNAL":
		return "BEGIN:VJOURNAL\r\nUID:" + uid + "\r\nDTSTAMP:20260101T000000Z\r\n" + dtstart + "\r\nSUMMARY:Journal\r\nEND:VJOURNAL\r\n"
	case "VFREEBUSY":
		return "BEGIN:VFREEBUSY\r\nUID:" + uid + "\r\nDTSTAMP:20260101T000000Z\r\nFREEBUSY:20260601T100000Z/20260601T110000Z\r\nEND:VFREEBUSY\r\n"
	default:
		return "BEGIN:VEVENT\r\nUID:" + uid + "\r\nDTSTAMP:20260101T000000Z\r\n" + dtstart + "\r\n" + dtend + "\r\nSUMMARY:Event\r\nEND:VEVENT\r\n"
	}
}

func strictCalendarDataDocument(version string, zones []strictCalendarZone, components ...string) []byte {
	var body strings.Builder
	body.WriteString("BEGIN:VCALENDAR\r\nVERSION:" + version + "\r\nPRODID:-//caldavtest//EN\r\n")
	for _, zone := range zones {
		body.WriteString(strictCalendarZoneComponent(zone))
	}
	for _, component := range components {
		body.WriteString(component)
	}
	body.WriteString("END:VCALENDAR\r\n")
	return []byte(body.String())
}

func strictCalendarRecurringControl(uid string) []byte {
	master := strictCalendarComponent("VEVENT", uid, "")
	master = strings.Replace(master, "SUMMARY:Event", "RRULE:FREQ=DAILY;COUNT=3\r\nSUMMARY:Event", 1)
	override := strictCalendarComponent("VEVENT", uid, "")
	override = strings.Replace(override, "DTSTAMP:", "RECURRENCE-ID:20260602T100000Z\r\nDTSTAMP:", 1)
	override = strings.ReplaceAll(override, "20260601T", "20260602T")
	return strictCalendarDataDocument("2.0", nil, master, override)
}

func strictCalendarComponents(ctx context.Context, t *harness.T, calendar string) (map[string]bool, bool, error) {
	response, err := strictReportPropfind(ctx, t, calendar, false, `<C:supported-calendar-component-set xmlns:C="urn:ietf:params:xml:ns:caldav"/>`)
	if err != nil {
		return nil, false, err
	}
	property := strictXMLProperty(response, caldavNamespace, "supported-calendar-component-set", 200)
	if property == nil {
		if strictXMLProperty(response, caldavNamespace, "supported-calendar-component-set", 404) != nil {
			return map[string]bool{}, false, nil
		}
		return nil, false, fmt.Errorf("supported-calendar-component-set propstat missing")
	}
	components := map[string]bool{}
	for _, component := range strictXMLChildren(property, caldavNamespace, "comp") {
		name := strings.ToUpper(strictXMLAttr(component, "", "name"))
		if name != "" {
			components[name] = true
		}
	}
	if len(components) == 0 {
		return nil, false, fmt.Errorf("supported-calendar-component-set is empty")
	}
	return components, true, nil
}

func strictCalendarMediaTypes(ctx context.Context, t *harness.T, calendar string) ([]strictCalendarMedia, error) {
	response, err := strictReportPropfind(ctx, t, calendar, false, `<C:supported-calendar-data xmlns:C="urn:ietf:params:xml:ns:caldav"/>`)
	if err != nil {
		return nil, err
	}
	property := strictXMLProperty(response, caldavNamespace, "supported-calendar-data", 200)
	if property == nil {
		if strictXMLProperty(response, caldavNamespace, "supported-calendar-data", 404) != nil {
			return []strictCalendarMedia{{contentType: "text/calendar", version: "2.0"}}, nil
		}
		return nil, fmt.Errorf("supported-calendar-data propstat missing")
	}
	var media []strictCalendarMedia
	for _, data := range strictXMLChildren(property, caldavNamespace, "calendar-data") {
		contentType := strictXMLAttr(data, "", "content-type")
		if contentType == "" {
			contentType = "text/calendar"
		}
		version := strictXMLAttr(data, "", "version")
		if version == "" {
			version = "2.0"
		}
		media = append(media, strictCalendarMedia{contentType: contentType, version: version})
	}
	if len(media) == 0 {
		return nil, fmt.Errorf("supported-calendar-data is empty")
	}
	return media, nil
}

func strictCalendarMediaSupported(media []strictCalendarMedia, contentType, version string) bool {
	for _, candidate := range media {
		if strings.EqualFold(candidate.contentType, contentType) && candidate.version == version {
			return true
		}
	}
	return false
}

func strictPutCalendarData(ctx context.Context, t *harness.T, path string, body []byte, contentType string) (*client.Response, error) {
	t.Fixtures.Track(path)
	return t.Fixtures.Request(ctx, "PUT", path, body, map[string]string{"Content-Type": contentType})
}

func strictExpectValidCalendarDataPut(ctx context.Context, t *harness.T, label, path string, body []byte) error {
	resp, err := strictPutCalendarData(ctx, t, path, body, "text/calendar; charset=utf-8")
	if err != nil {
		return err
	}
	if resp.Status != 200 && resp.Status != 201 && resp.Status != 204 {
		return fmt.Errorf("%s: valid control PUT returned HTTP %d", label, resp.Status)
	}
	return nil
}

func strictRunCalendarDataProbe(ctx context.Context, t *harness.T, calendar string, probe strictCalendarDataProbe) error {
	contentType := probe.contentType
	if contentType == "" {
		contentType = "text/calendar; charset=utf-8"
	}
	createPath := fixtures.JoinPath(calendar, probe.name+"-create.ics")
	resp, err := strictPutCalendarData(ctx, t, createPath, probe.body, contentType)
	if err != nil {
		return err
	}
	strictExpectErrorIn(t, probe.name+" create", resp, caldavNamespace, probe.precondition, 403, 409)
	created, err := t.Fixtures.GET(ctx, createPath)
	if err != nil {
		return err
	}
	if created.Status != 404 {
		t.Errorf("%s create: target GET returned HTTP %d, want 404", probe.name, created.Status)
	}
	overwritePath := fixtures.JoinPath(calendar, probe.name+"-overwrite.ics")
	if err := strictExpectValidCalendarDataPut(ctx, t, probe.name+" baseline", overwritePath, probe.baseline); err != nil {
		return err
	}
	baseline, err := t.Fixtures.GET(ctx, overwritePath)
	if err != nil {
		return err
	}
	if baseline.Status != 200 {
		return fmt.Errorf("%s: baseline GET returned HTTP %d", probe.name, baseline.Status)
	}
	resp, err = strictPutCalendarData(ctx, t, overwritePath, probe.body, contentType)
	if err != nil {
		return err
	}
	strictExpectErrorIn(t, probe.name+" overwrite", resp, caldavNamespace, probe.precondition, 403, 409)
	stored, err := t.Fixtures.GET(ctx, overwritePath)
	if err != nil {
		return err
	}
	if stored.Status != 200 {
		t.Errorf("%s overwrite: source GET returned HTTP %d, want 200", probe.name, stored.Status)
	} else if !ical.EqualUnordered(baseline.Body, stored.Body) {
		t.Errorf("%s overwrite: source changed semantically", probe.name)
	}
	return nil
}

func strictNewCalendarDataProbe(name, precondition, contentType, uid string, body []byte) strictCalendarDataProbe {
	return strictCalendarDataProbe{
		name: name, precondition: precondition, contentType: contentType, body: body,
		baseline: strictCalendarDataDocument("2.0", nil, strictCalendarComponent("VEVENT", uid, "")),
	}
}

func registerStrictCalendarData(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-calendar-data",
		Cases: []harness.Case{
			{
				ID: "19d.29-invalid-calendar-object-data", Group: "strict-calendar-data", Kind: harness.Negative,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					calendar := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.CalendarHome, "strict-calendar-data"), "/")
					if err := t.Fixtures.MKCALENDAR(ctx, calendar, "strict-calendar-data", "VEVENT", "VTODO"); err != nil {
						return err
					}
					components, componentsPresent, err := strictCalendarComponents(ctx, t, calendar)
					if err != nil {
						return err
					}
					if componentsPresent && !components["VEVENT"] {
						return fmt.Errorf("calendar fixture does not advertise VEVENT support")
					}
					media, err := strictCalendarMediaTypes(ctx, t, calendar)
					if err != nil {
						return err
					}
					uid := func(name string) string {
						return fmt.Sprintf("strict-calendar-data-%s-%x@caldavtest.local", name, t.Fixtures.RNG().Uint64())
					}
					recurringUID := uid("valid-recurring")
					if err := strictExpectValidCalendarDataPut(ctx, t, "valid recurring control", fixtures.JoinPath(calendar, "valid-recurring.ics"), strictCalendarRecurringControl(recurringUID)); err != nil {
						return err
					}
					var probes []strictCalendarDataProbe
					if !componentsPresent || components["VTODO"] {
						controlUID := uid("valid-vtodo")
						if err := strictExpectValidCalendarDataPut(ctx, t, "valid VTODO control", fixtures.JoinPath(calendar, "valid-vtodo.ics"), strictCalendarDataDocument("2.0", nil, strictCalendarComponent("VTODO", controlUID, ""))); err != nil {
							return err
						}
						mixedUID := uid("mixed")
						probes = append(probes, strictNewCalendarDataProbe("mixed-components", "valid-calendar-object-resource", "", mixedUID, strictCalendarDataDocument("2.0", nil,
							strictCalendarComponent("VEVENT", mixedUID, ""), strictCalendarComponent("VTODO", mixedUID, ""))))
					} else {
						t.Notef("mixed-component variant skipped: VTODO is not advertised")
					}
					methodUID := uid("method-property")
					methodBody := strings.Replace(string(strictCalendarDataDocument("2.0", nil, strictCalendarComponent("VEVENT", methodUID, ""))), "BEGIN:VCALENDAR\r\n", "BEGIN:VCALENDAR\r\nMETHOD:REQUEST\r\n", 1)
					probes = append(probes, strictNewCalendarDataProbe("method-property", "valid-calendar-object-resource", "", methodUID, []byte(methodBody)))
					validZoneUID := uid("valid-zone")
					validZone := strictCalendarZone{id: strictCalendarDataTZID, offset: "+0200"}
					if err := strictExpectValidCalendarDataPut(ctx, t, "valid VTIMEZONE control", fixtures.JoinPath(calendar, "valid-zone.ics"), strictCalendarDataDocument("2.0", []strictCalendarZone{validZone}, strictCalendarComponent("VEVENT", validZoneUID, strictCalendarDataTZID))); err != nil {
						return err
					}
					for _, probe := range []struct {
						name         string
						precondition string
						zones        []strictCalendarZone
					}{
						{name: "mismatched-vtimezone", precondition: "valid-calendar-object-resource", zones: []strictCalendarZone{{id: strictCalendarDataOtherTZID, offset: "+0200"}}},
						{name: "conflicting-vtimezone", precondition: "valid-calendar-data", zones: []strictCalendarZone{{id: strictCalendarDataTZID, offset: "+0200"}, {id: strictCalendarDataTZID, offset: "-0500"}}},
						{name: "malformed-vtimezone", precondition: "valid-calendar-data", zones: []strictCalendarZone{{id: strictCalendarDataTZID, offset: "+0200", malformed: true}}},
					} {
						probeUID := uid(probe.name)
						probes = append(probes, strictNewCalendarDataProbe(probe.name, probe.precondition, "", probeUID, strictCalendarDataDocument("2.0", probe.zones, strictCalendarComponent("VEVENT", probeUID, strictCalendarDataTZID))))
					}
					if componentsPresent {
						unsupported := ""
						for _, candidate := range []string{"VJOURNAL", "VFREEBUSY"} {
							if !components[candidate] {
								unsupported = candidate
								break
							}
						}
						if unsupported == "" {
							t.Notef("unsupported-component variant skipped: all candidate components are advertised")
						} else {
							probeUID := uid("unsupported-component")
							probes = append(probes, strictNewCalendarDataProbe("unsupported-component", "supported-calendar-component", "", probeUID, strictCalendarDataDocument("2.0", nil, strictCalendarComponent(unsupported, probeUID, ""))))
						}
					} else {
						t.Notef("unsupported-component variant skipped: collection accepts all component types")
					}
					version := ""
					for _, candidate := range []string{"1.0", "9.9"} {
						if !strictCalendarMediaSupported(media, "text/calendar", candidate) {
							version = candidate
							break
						}
					}
					if version == "" {
						t.Notef("unsupported-version variant skipped: candidate versions are advertised")
					} else {
						probeUID := uid("unsupported-version")
						probes = append(probes, strictNewCalendarDataProbe("unsupported-version", "supported-calendar-data", "text/calendar; version="+version, probeUID, strictCalendarDataDocument(version, nil, strictCalendarComponent("VEVENT", probeUID, ""))))
					}
					if strictCalendarMediaSupported(media, strictCalendarDataMediaType, "2.0") {
						t.Notef("unsupported-media-type variant skipped: custom media type is advertised")
					} else {
						probeUID := uid("unsupported-media")
						probes = append(probes, strictNewCalendarDataProbe("unsupported-media", "supported-calendar-data", strictCalendarDataMediaType, probeUID, strictCalendarDataDocument("2.0", nil, strictCalendarComponent("VEVENT", probeUID, ""))))
					}
					for _, probe := range probes {
						if err := strictRunCalendarDataProbe(ctx, t, calendar, probe); err != nil {
							return err
						}
					}
					missingZoneUID := uid("missing-vtimezone")
					missingZonePath := fixtures.JoinPath(calendar, "missing-vtimezone.ics")
					missingZoneResp, err := strictPutCalendarData(ctx, t, missingZonePath, strictCalendarDataDocument("2.0", nil, strictCalendarComponent("VEVENT", missingZoneUID, strictCalendarDataTZID)), "text/calendar; charset=utf-8")
					if err != nil {
						return err
					}
					switch {
					case missingZoneResp.Status >= 200 && missingZoneResp.Status < 300:
						t.Notef("missing-vtimezone: server accepted a TZID without a VTIMEZONE definition (interoperability reading; RFC 5545 3.2.19 asks for a VTIMEZONE per unique TZID but its own examples use bare zone names)")
						if err := t.Fixtures.DELETE(ctx, missingZonePath); err != nil {
							return err
						}
					case missingZoneResp.Status == 403 || missingZoneResp.Status == 409:
						t.Notef("missing-vtimezone: server rejected a TZID without a VTIMEZONE definition with HTTP %d (RFC 5545 3.2.19 reading)", missingZoneResp.Status)
					default:
						t.Errorf("missing-vtimezone: PUT returned HTTP %d, want 2xx or 403/409", missingZoneResp.Status)
					}
					return nil
				},
			},
		},
	})
}
