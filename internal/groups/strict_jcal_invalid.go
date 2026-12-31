package groups

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

type strictJCalInvalidProbe struct {
	name          string
	preconditions []string
	mutate        func([]any)
	raw           func([]byte) []byte
}

func strictJCalInvalidParams() map[string]any {
	return map[string]any{}
}

func strictJCalInvalidNewProperty(name string, parameters map[string]any, valueType string, values ...any) []any {
	property := []any{name, parameters, valueType}
	return append(property, values...)
}

func strictJCalInvalidControl(uid string) []any {
	rootProperties := []any{
		strictJCalInvalidNewProperty("version", strictJCalInvalidParams(), "text", "2.0"),
		strictJCalInvalidNewProperty("prodid", strictJCalInvalidParams(), "text", "-//caldavtest//EN"),
	}
	eventProperties := []any{
		strictJCalInvalidNewProperty("uid", strictJCalInvalidParams(), "text", uid),
		strictJCalInvalidNewProperty("dtstamp", strictJCalInvalidParams(), "date-time", "2026-01-01T00:00:00Z"),
		strictJCalInvalidNewProperty("dtstart", strictJCalInvalidParams(), "date-time", "2026-02-02T09:00:00Z"),
		strictJCalInvalidNewProperty("dtend", strictJCalInvalidParams(), "date-time", "2026-02-02T10:00:00Z"),
		strictJCalInvalidNewProperty("summary", strictJCalInvalidParams(), "text", "Structured values"),
		strictJCalInvalidNewProperty("geo", strictJCalInvalidParams(), "float", []any{json.Number("37.386013"), json.Number("-122.082932")}),
		strictJCalInvalidNewProperty("request-status", strictJCalInvalidParams(), "text", []any{"2.0", "Success"}),
		strictJCalInvalidNewProperty("request-status", strictJCalInvalidParams(), "text", []any{"3.7", "Invalid calendar user", "ATTENDEE:mailto:jsmith@example.org"}),
		strictJCalInvalidNewProperty("attendee", map[string]any{
			"delegated-to":      []any{"mailto:jdoe@example.org", "mailto:jqpublic@example.org"},
			"partstat":          "ACCEPTED",
			"x-caldavtest-meta": "Metadata",
		}, "cal-address", "mailto:jsmith@example.org"),
		strictJCalInvalidNewProperty("categories", strictJCalInvalidParams(), "text", "Meetings", "Work"),
		strictJCalInvalidNewProperty("x-caldavtest-coffee-data", map[string]any{"x-caldavtest-meta": "Metadata"}, "unknown", "Stenophylla;Guinea\\,Africa"),
		strictJCalInvalidNewProperty("x-caldavtest-deadline", strictJCalInvalidParams(), "date-time", "2011-05-12T12:00:00Z"),
	}
	event := []any{"vevent", eventProperties, []any{}}
	extension := []any{"x-caldavtest-component", []any{
		strictJCalInvalidNewProperty("x-caldavtest-inner", strictJCalInvalidParams(), "unknown", "inner-value"),
	}, []any{}}
	return []any{"vcalendar", rootProperties, []any{event, extension}}
}

func strictJCalInvalidExpectedICalendar(uid string) []byte {
	body := string(strictJCalStructuredBody(uid))
	return []byte(strings.ReplaceAll(body, ";VALUE=DATE-TIME", ""))
}

func strictJCalInvalidEvent(root []any) []any {
	components, _ := root[2].([]any)
	for _, raw := range components {
		component, _ := raw.([]any)
		if len(component) == 3 && component[0] == "vevent" {
			return component
		}
	}
	return nil
}

func strictJCalInvalidProperty(component []any, name string, occurrence int) []any {
	properties, _ := component[1].([]any)
	seen := 0
	for _, raw := range properties {
		property, _ := raw.([]any)
		if len(property) >= 4 && property[0] == name {
			if seen == occurrence {
				return property
			}
			seen++
		}
	}
	return nil
}

func strictJCalInvalidSetProperty(component []any, name string, occurrence int, replacement []any) {
	properties, _ := component[1].([]any)
	seen := 0
	for i, raw := range properties {
		property, _ := raw.([]any)
		if len(property) >= 4 && property[0] == name {
			if seen == occurrence {
				properties[i] = replacement
				return
			}
			seen++
		}
	}
}

func strictJCalInvalidProbes() []strictJCalInvalidProbe {
	validData := []string{"valid-calendar-data"}
	return []strictJCalInvalidProbe{
		{name: "malformed-json", preconditions: validData, raw: func([]byte) []byte { return []byte(`["vcalendar",`) }},
		{name: "trailing-json", preconditions: validData, raw: func(body []byte) []byte { return append(body, " {}"...) }},
		{name: "root-object", preconditions: validData, raw: func([]byte) []byte { return []byte(`{"vcalendar":[]}`) }},
		{name: "root-name", preconditions: validData, mutate: func(root []any) { root[0] = "vcard" }},
		{name: "uppercase-component", preconditions: validData, mutate: func(root []any) { root[0] = "VCALENDAR" }},
		{name: "component-length", preconditions: validData, raw: func(body []byte) []byte {
			if len(body) == 0 {
				return body
			}
			return append(body[:len(body)-1], []byte(`,"unexpected"]`)...)
		}},
		{name: "properties-shape", preconditions: validData, mutate: func(root []any) { strictJCalInvalidEvent(root)[1] = "invalid" }},
		{name: "components-shape", preconditions: validData, mutate: func(root []any) { root[2] = map[string]any{} }},
		{name: "property-length", preconditions: validData, mutate: func(root []any) {
			strictJCalInvalidSetProperty(strictJCalInvalidEvent(root), "uid", 0, []any{"uid", strictJCalInvalidParams(), "text"})
		}},
		{name: "uppercase-property", preconditions: validData, mutate: func(root []any) { strictJCalInvalidProperty(strictJCalInvalidEvent(root), "uid", 0)[0] = "UID" }},
		{name: "parameters-shape", preconditions: validData, mutate: func(root []any) { strictJCalInvalidProperty(strictJCalInvalidEvent(root), "uid", 0)[1] = []any{} }},
		{name: "uppercase-parameter", preconditions: validData, mutate: func(root []any) {
			parameters := strictJCalInvalidProperty(strictJCalInvalidEvent(root), "attendee", 0)[1].(map[string]any)
			parameters["PARTSTAT"] = parameters["partstat"]
			delete(parameters, "partstat")
		}},
		{name: "value-parameter", preconditions: validData, mutate: func(root []any) {
			strictJCalInvalidProperty(strictJCalInvalidEvent(root), "dtstart", 0)[1].(map[string]any)["value"] = "DATE-TIME"
		}},
		{name: "parameter-value", preconditions: validData, mutate: func(root []any) {
			strictJCalInvalidProperty(strictJCalInvalidEvent(root), "attendee", 0)[1].(map[string]any)["delegated-to"] = []any{"mailto:jdoe@example.org", 7}
		}},
		{name: "uppercase-type", preconditions: validData, mutate: func(root []any) { strictJCalInvalidProperty(strictJCalInvalidEvent(root), "summary", 0)[2] = "TEXT" }},
		{name: "geo-shape", preconditions: validData, mutate: func(root []any) {
			strictJCalInvalidProperty(strictJCalInvalidEvent(root), "geo", 0)[3] = "37.386013;-122.082932"
		}},
		{name: "geo-coordinate-type", preconditions: validData, mutate: func(root []any) {
			strictJCalInvalidProperty(strictJCalInvalidEvent(root), "geo", 0)[3] = []any{"37.386013", json.Number("-122.082932")}
		}},
		{name: "request-status-shape", preconditions: validData, mutate: func(root []any) {
			strictJCalInvalidProperty(strictJCalInvalidEvent(root), "request-status", 0)[3] = "2.0;Success"
		}},
		{name: "request-status-arity", preconditions: validData, mutate: func(root []any) {
			strictJCalInvalidProperty(strictJCalInvalidEvent(root), "request-status", 1)[3] = []any{"3.7", "Invalid calendar user", "ATTENDEE:mailto:jsmith@example.org", "extra"}
		}},
		{name: "date-time-format", preconditions: validData, mutate: func(root []any) {
			strictJCalInvalidProperty(strictJCalInvalidEvent(root), "dtstart", 0)[3] = "20260202T090000Z"
		}},
		{name: "categories-structure", preconditions: validData, mutate: func(root []any) {
			strictJCalInvalidSetProperty(strictJCalInvalidEvent(root), "categories", 0, strictJCalInvalidNewProperty("categories", strictJCalInvalidParams(), "text", []any{"Meetings", "Work"}))
		}},
		{name: "unknown-value-type", preconditions: validData, mutate: func(root []any) {
			strictJCalInvalidProperty(strictJCalInvalidEvent(root), "x-caldavtest-coffee-data", 0)[3] = 7
		}},
		{name: "text-number", preconditions: validData, mutate: func(root []any) { strictJCalInvalidProperty(strictJCalInvalidEvent(root), "summary", 0)[3] = 7 }},
		{name: "cal-address-number", preconditions: validData, mutate: func(root []any) { strictJCalInvalidProperty(strictJCalInvalidEvent(root), "attendee", 0)[3] = 7 }},
	}
}

func strictJCalInvalidBody(root []any, probe strictJCalInvalidProbe) ([]byte, error) {
	encoded, err := json.Marshal(root)
	if err != nil {
		return nil, err
	}
	decoder := json.NewDecoder(bytes.NewReader(encoded))
	decoder.UseNumber()
	var cloned []any
	if err := decoder.Decode(&cloned); err != nil {
		return nil, err
	}
	if probe.mutate != nil {
		probe.mutate(cloned)
	}
	encoded, err = json.Marshal(cloned)
	if err != nil {
		return nil, err
	}
	if probe.raw != nil {
		encoded = probe.raw(encoded)
	}
	return encoded, nil
}

func strictJCalInvalidPut(ctx context.Context, t *harness.T, path string, body []byte) (*client.Response, error) {
	t.Fixtures.Track(path)
	return t.Fixtures.Request(ctx, "PUT", path, body, map[string]string{"Content-Type": strictJCalStructuredMediaType})
}

func strictJCalInvalidExpectError(t *harness.T, label string, resp *client.Response, preconditions ...string) bool {
	valid := strictExpectStatus(t, label, resp, 403, 409)
	root, err := strictParseXML(resp.Body)
	if err != nil {
		t.Errorf("%s: malformed error XML: %v", label, err)
		return false
	}
	if root == nil || root.Name.Space != davNamespace || root.Name.Local != "error" {
		t.Errorf("%s: error response root is not DAV:error", label)
		return false
	}
	for _, child := range root.Children {
		for _, precondition := range preconditions {
			if child.Name.Space == caldavNamespace && child.Name.Local == precondition {
				return valid
			}
		}
	}
	t.Errorf("%s: DAV:error missing direct child preconditions %q", label, preconditions)
	return false
}

func strictJCalInvalidGetJCal(ctx context.Context, t *harness.T, label, path, uid string) (bool, error) {
	resp, err := t.Client.Do(ctx, client.Request{
		Method: "GET", Path: path,
		Headers: map[string]string{"Accept": strictJCalStructuredMediaType},
	})
	if err != nil {
		return false, err
	}
	strictNoteStatus(t, label, resp)
	if resp.Status != 200 {
		t.Errorf("%s: HTTP %d, want 200", label, resp.Status)
		return false, nil
	}
	valid := strictJCalStructuredExpectMediaType(t, label, resp.Headers.Get("Content-Type"), strictJCalStructuredMediaType)
	strictJCalStructuredVerify(t, label, resp.Body, uid)
	return valid, nil
}

func strictJCalInvalidRunControl(ctx context.Context, t *harness.T, calendar string, textSupported bool) error {
	uid := fmt.Sprintf("strict-jcal-invalid-control-%x@caldavtest.local", t.Fixtures.RNG().Uint64())
	path := fixtures.JoinPath(calendar, "control.json")
	body, err := json.Marshal(strictJCalInvalidControl(uid))
	if err != nil {
		return err
	}
	resp, err := strictJCalInvalidPut(ctx, t, path, body)
	if err != nil {
		return err
	}
	label := "19e.20 valid jCal control"
	strictNoteStatus(t, label+" PUT", resp)
	if resp.Status != 200 && resp.Status != 201 && resp.Status != 204 {
		t.Errorf("%s PUT: HTTP %d, want 200, 201, or 204", label, resp.Status)
		return fmt.Errorf("valid jCal control was not stored")
	}
	valid, err := strictJCalInvalidGetJCal(ctx, t, label+" jCal GET", path, uid)
	if err != nil {
		return err
	}
	if !valid {
		return fmt.Errorf("valid jCal control retrieval failed")
	}
	if !textSupported {
		t.Notef("19e.20 iCalendar retrieval skipped: text/calendar is not advertised for this calendar")
		return nil
	}
	stored, err := t.Client.Do(ctx, client.Request{
		Method: "GET", Path: path,
		Headers: map[string]string{"Accept": "text/calendar"},
	})
	if err != nil {
		return err
	}
	strictNoteStatus(t, label+" iCalendar GET", stored)
	if stored.Status != 200 {
		t.Errorf("%s iCalendar GET: HTTP %d, want 200", label, stored.Status)
		return nil
	}
	strictJCalStructuredExpectMediaType(t, label+" iCalendar GET", stored.Headers.Get("Content-Type"), "text/calendar")
	if !strictJCalStructuredICalendarEqual(stored.Body, strictJCalInvalidExpectedICalendar(uid)) {
		t.Errorf("%s: iCalendar conversion changed the control semantics", label)
	}
	return nil
}

func strictJCalInvalidRunProbe(ctx context.Context, t *harness.T, calendar string, probe strictJCalInvalidProbe, overwrite bool) error {
	mode := "create"
	if overwrite {
		mode = "overwrite"
	}
	uid := fmt.Sprintf("strict-jcal-invalid-%s-%s-%x@caldavtest.local", probe.name, mode, t.Fixtures.RNG().Uint64())
	path := fixtures.JoinPath(calendar, probe.name+"-"+mode+".json")
	root := strictJCalInvalidControl(uid)
	label := "19e.20 " + probe.name + " " + mode
	if overwrite {
		baseline, err := json.Marshal(root)
		if err != nil {
			return err
		}
		resp, err := strictJCalInvalidPut(ctx, t, path, baseline)
		if err != nil {
			return err
		}
		strictNoteStatus(t, label+" baseline PUT", resp)
		if resp.Status != 200 && resp.Status != 201 && resp.Status != 204 {
			t.Errorf("%s baseline PUT: HTTP %d, want 200, 201, or 204", label, resp.Status)
			return fmt.Errorf("%s valid baseline was not stored", label)
		}
		valid, err := strictJCalInvalidGetJCal(ctx, t, label+" baseline GET", path, uid)
		if err != nil {
			return err
		}
		if !valid {
			return fmt.Errorf("%s valid baseline retrieval failed", label)
		}
	}
	body, err := strictJCalInvalidBody(root, probe)
	if err != nil {
		return err
	}
	resp, err := strictJCalInvalidPut(ctx, t, path, body)
	if err != nil {
		return err
	}
	strictJCalInvalidExpectError(t, label+" rejection", resp, probe.preconditions...)
	if overwrite {
		_, err := strictJCalInvalidGetJCal(ctx, t, label+" preserved baseline", path, uid)
		return err
	}
	stored, err := t.Client.Do(ctx, client.Request{
		Method: "GET", Path: path,
		Headers: map[string]string{"Accept": strictJCalStructuredMediaType},
	})
	if err != nil {
		return err
	}
	if stored.Status != 404 {
		t.Errorf("%s: rejected create target GET returned HTTP %d, want 404", label, stored.Status)
	}
	return nil
}

func strictJCalInvalidVersionProbe() strictJCalInvalidProbe {
	return strictJCalInvalidProbe{
		name: "unsupported-version", preconditions: []string{"supported-calendar-data", "valid-calendar-data"},
		mutate: func(root []any) { strictJCalInvalidProperty(root, "version", 0)[3] = "9.9" },
	}
}

func strictJCalInvalidRun(ctx context.Context, t *harness.T) error {
	calendar := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.CalendarHome, "strict-jcal-invalid"), "/")
	if err := t.Fixtures.MKCALENDAR(ctx, calendar, "strict-jcal-invalid", "VEVENT"); err != nil {
		return err
	}
	media, err := strictCalendarMediaTypes(ctx, t, calendar)
	if err != nil {
		return err
	}
	if !strictCalendarMediaSupported(media, strictJCalStructuredMediaType, "2.0") {
		return fmt.Errorf("jCal input is not advertised for this calendar: %w", fixtures.ErrUnsupported)
	}
	textSupported := strictCalendarMediaSupported(media, "text/calendar", "2.0")
	if err := strictJCalInvalidRunControl(ctx, t, calendar, textSupported); err != nil {
		return err
	}
	probes := strictJCalInvalidProbes()
	if strictCalendarMediaSupported(media, strictJCalStructuredMediaType, "9.9") {
		t.Notef("19e.20 unsupported-version variants skipped: version 9.9 is advertised")
	} else {
		probes = append(probes, strictJCalInvalidVersionProbe())
	}
	for _, probe := range probes {
		for _, overwrite := range []bool{false, true} {
			if err := strictJCalInvalidRunProbe(ctx, t, calendar, probe, overwrite); err != nil {
				return err
			}
		}
	}
	return nil
}

func registerStrictJCalInvalid(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-jcal-invalid",
		Cases: []harness.Case{
			{
				ID: "19e.20-jcal-invalid-input", Group: "strict-jcal-invalid", Kind: harness.Negative,
				Requires: []string{"calendar-access"}, RequiresFunc: jcalRequired,
				Run: strictJCalInvalidRun,
			},
		},
	})
}
