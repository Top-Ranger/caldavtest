package groups

import (
	"bytes"
	"crypto/sha256"
	"encoding/xml"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"testing"
	"time"

	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

func strictSchedulingMatrixFakeReadComponents(payload []byte) map[string]bool {
	components := map[string]bool{}
	decoder := xml.NewDecoder(bytes.NewReader(payload))
	for {
		token, err := decoder.Token()
		if err != nil {
			break
		}
		start, ok := token.(xml.StartElement)
		if !ok || start.Name.Local != "comp" {
			continue
		}
		for _, attribute := range start.Attr {
			if attribute.Name.Local == "name" {
				components[strings.ToUpper(attribute.Value)] = true
			}
		}
	}
	return components
}

func (f *strictSchedulingFake) strictSchedulingMatrixFakeComponentProperty(w http.ResponseWriter, path string, payload []byte) bool {
	if f.matrixModel && f.calendars[path] && strings.Contains(string(payload), "schedule-calendar-transp") {
		value := "opaque"
		if f.matrixTransparent {
			value = "transparent"
		}
		w.WriteHeader(207)
		_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:response><D:href>%s</D:href><D:propstat><D:prop><C:schedule-calendar-transp><C:%s/></C:schedule-calendar-transp></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`, path, value)
		return true
	}
	if !f.matrixModel || !f.calendars[path] || !strings.Contains(string(payload), "supported-calendar-component-set") {
		return false
	}
	code := 200
	if !f.matrixComponentsPresent {
		code = 404
	}
	var names []string
	for name := range f.matrixComponents[path] {
		names = append(names, name)
	}
	sort.Strings(names)
	w.WriteHeader(207)
	_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:response><D:href>%s</D:href><D:propstat><D:prop><C:supported-calendar-component-set>`, path)
	if code == 200 {
		for _, name := range names {
			_, _ = fmt.Fprintf(w, `<C:comp name="%s"/>`, name)
		}
	}
	_, _ = fmt.Fprintf(w, `</C:supported-calendar-component-set></D:prop><D:status>HTTP/1.1 %d Status</D:status></D:propstat></D:response></D:multistatus>`, code)
	return true
}

func strictSchedulingMatrixFakeNormalize(body []byte) []byte {
	lines := ical.Unfold(string(body))
	for i := 0; i+1 < len(lines); i++ {
		first := strings.ToUpper(strings.TrimSpace(lines[i]))
		second := strings.ToUpper(strings.TrimSpace(lines[i+1]))
		if strings.HasPrefix(first, "BEGIN:") || strings.HasPrefix(first, "END:") || strings.HasPrefix(second, "BEGIN:") || strings.HasPrefix(second, "END:") {
			continue
		}
		lines[i], lines[i+1] = lines[i+1], lines[i]
	}
	var folded []string
	for _, line := range lines {
		folded = append(folded, strictPayloadFoldLine(line, 55, true)...)
	}
	return []byte(strings.Join(folded, "\r\n") + "\r\n")
}

func strictSchedulingMatrixFakeUID(body []byte) string {
	for _, property := range strictICalProperties(body, "UID") {
		if property.Component != "VCALENDAR" && property.Component != "VTIMEZONE" {
			return property.Value
		}
	}
	return ""
}

func strictSchedulingMatrixFakeDeliveryPath(target string, payload []byte) string {
	sum := sha256.Sum256([]byte(strictSchedulingMatrixFakeUID(payload)))
	return strings.TrimSuffix(target, "/") + fmt.Sprintf("/delivered-%x.ics", sum[:8])
}

func strictSchedulingMatrixFakeMessage(payload []byte, method, fault string, normalize bool) []byte {
	body := payload
	if fault != "preserve-agent" {
		body, _ = strictForceSendRewrite(body, true)
	}
	components := strictSchedulingMatrixComponents(body)
	component := "VEVENT"
	if len(components) != 0 {
		component = components[0]
	}
	target := strictAllowedChangeTarget{component: component}
	body, _ = strictAllowedChangeEditProperty(body, strictAllowedChangeTarget{component: "VCALENDAR"}, "METHOD", "add", method)
	if method == "ADD" || method == "CANCEL" {
		body, _ = strictAllowedChangeEditProperty(body, target, "SEQUENCE", "modify", "1")
	}
	if method == "CANCEL" {
		body, _ = strictAllowedChangeEditProperty(body, target, "STATUS", "add", "CANCELLED")
	}
	if fault == "wrong-uid" {
		body, _ = strictAllowedChangeEditProperty(body, target, "UID", "modify", "wrong-uid@caldavtest.local")
	}
	if normalize {
		body = strictSchedulingMatrixFakeNormalize(body)
	}
	return body
}

func (f *strictSchedulingFake) strictSchedulingMatrixFakeUpdate(uid, prefix, name, address, parameter, value string) {
	for path, body := range f.objects {
		if !strings.HasPrefix(path, prefix) || strictSchedulingMatrixFakeUID(body) != uid {
			continue
		}
		updated, err := strictForceSendSetParameter(body, name, address, parameter, value)
		if err == nil {
			f.objects[path] = updated
		}
	}
}

func (f *strictSchedulingFake) strictSchedulingMatrixFakeDeliver(username, method string, payload []byte, partstat string) {
	f.deliveries++
	if f.agentFault == "missing" {
		return
	}
	if f.agentFault == "wrong-method" {
		if method == "CANCEL" {
			method = "REQUEST"
		} else {
			method = "CANCEL"
		}
	}
	if partstat != "" {
		payload, _ = strictForceSendSetParameter(payload, "ATTENDEE", "mailto:alice@example.test", "PARTSTAT", partstat)
	}
	f.agentMessages++
	inboxBase := "/inbox"
	if username == "alice" {
		inboxBase = "/inbox-bob"
	}
	inboxPath := fmt.Sprintf("%s/agent-%04d.ics", inboxBase, f.agentMessages)
	f.objects[inboxPath] = strictSchedulingMatrixFakeMessage(payload, method, f.agentFault, f.matrixNormalize)
	if f.matrixCalendarFault == "missing" || username == "alice" && f.matrixCalendarFault == "missing-reply-update" {
		return
	}
	uid := strictSchedulingMatrixFakeUID(payload)
	if username == "alice" {
		for path, body := range f.objects {
			if strings.HasPrefix(path, "/inbox") || strictSchedulingMatrixFakeUID(body) != uid {
				continue
			}
			updated := body
			if strings.HasPrefix(path, "/calendars/bob/") {
				updated, _ = strictForceSendSetParameter(updated, "ATTENDEE", "mailto:alice@example.test", "PARTSTAT", partstat)
				if f.matrixCalendarFault != "missing-status" {
					updated, _ = strictForceSendSetParameter(updated, "ATTENDEE", "mailto:alice@example.test", "SCHEDULE-STATUS", "2.0")
				}
			} else if strings.HasPrefix(path, "/calendars/") && f.matrixCalendarFault != "missing-status" {
				updated, _ = strictForceSendSetParameter(updated, "ORGANIZER", "mailto:bob@example.test", "SCHEDULE-STATUS", "1.2")
			}
			f.objects[path] = updated
		}
		return
	}
	target := "/calendars/original"
	if f.state.Present && f.state.Href != "" {
		target = strictDefaultCalendarHref(f.state.Href)
	}
	calendarPath := strictSchedulingMatrixFakeDeliveryPath(target, payload)
	if method == "CANCEL" {
		if bytes.Contains(f.objects[inboxPath], []byte("STATUS:CANCELLED")) && f.objects[calendarPath] != nil {
			updated := f.objects[calendarPath]
			for _, component := range strictSchedulingMatrixComponents(updated) {
				target := strictAllowedChangeTarget{component: component}
				for _, property := range []struct {
					name  string
					value string
				}{{name: "STATUS", value: "CANCELLED"}, {name: "SEQUENCE", value: "1"}} {
					operation := "add"
					if len(strictSchedulingMatrixProperties(updated, component, property.name)) != 0 {
						operation = "modify"
					}
					if changed, err := strictAllowedChangeEditProperty(updated, target, property.name, operation, property.value); err == nil {
						updated = changed
					}
				}
			}
			f.objects[calendarPath] = updated
			return
		}
		delete(f.objects, calendarPath)
		return
	}
	deliveryBody, _ := strictForceSendRewrite(payload, true)
	deliveryBody = strictSchedulingDeliveryBody(deliveryBody, "mailto:alice@example.test", true)
	components := strictSchedulingMatrixComponents(deliveryBody)
	if len(components) != 0 && f.matrixCalendarFault == "wrong-summary" && strings.Contains(string(payload), "Matrix request modified") {
		deliveryBody, _ = strictAllowedChangeEditProperty(deliveryBody, strictAllowedChangeTarget{component: components[0]}, "SUMMARY", "modify", "Fault summary")
	}
	if len(components) != 0 && f.matrixCalendarFault == "preserve-method" {
		deliveryBody, _ = strictAllowedChangeEditProperty(deliveryBody, strictAllowedChangeTarget{component: "VCALENDAR"}, "METHOD", "add", "REQUEST")
	}
	if f.matrixNormalize {
		deliveryBody = strictSchedulingMatrixFakeNormalize(deliveryBody)
	}
	f.objects[calendarPath] = deliveryBody
	if f.matrixCalendarFault != "missing-status" {
		f.strictSchedulingMatrixFakeUpdate(uid, "/calendars/bob/", "ATTENDEE", "mailto:alice@example.test", "SCHEDULE-STATUS", "2.0")
	}
}

func (f *strictSchedulingFake) strictSchedulingMatrixFakePost(w http.ResponseWriter, path string, payload []byte) bool {
	if !f.matrixModel || path != "/outbox" {
		return false
	}
	f.matrixPosts++
	if f.matrixFreeBusyFault == "malformed" {
		w.WriteHeader(200)
		_, _ = fmt.Fprint(w, `<broken`)
		return true
	}
	methods := strictSchedulingMatrixTopLevelProperties(payload, "METHOD")
	components := strictSchedulingMatrixComponents(payload)
	if len(methods) != 1 || !strings.EqualFold(methods[0].Value, "REQUEST") || len(components) != 1 || components[0] != "VFREEBUSY" {
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(400)
		_, _ = fmt.Fprint(w, `<D:error xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><C:valid-scheduling-message/></D:error>`)
		return true
	}
	uidProperties := strictSchedulingMatrixProperties(payload, "VFREEBUSY", "UID")
	startProperties := strictSchedulingMatrixProperties(payload, "VFREEBUSY", "DTSTART")
	endProperties := strictSchedulingMatrixProperties(payload, "VFREEBUSY", "DTEND")
	organizerProperties := strictSchedulingMatrixProperties(payload, "VFREEBUSY", "ORGANIZER")
	attendeeProperties := strictSchedulingMatrixProperties(payload, "VFREEBUSY", "ATTENDEE")
	if len(uidProperties) != 1 || len(startProperties) != 1 || len(endProperties) != 1 || len(organizerProperties) != 1 || len(attendeeProperties) != 1 {
		w.WriteHeader(400)
		return true
	}
	uid := uidProperties[0].Value
	queryStart, startErr := time.Parse("20060102T150405Z", startProperties[0].Value)
	queryEnd, endErr := time.Parse("20060102T150405Z", endProperties[0].Value)
	if startErr != nil || endErr != nil {
		w.WriteHeader(400)
		return true
	}
	organizer := organizerProperties[0].Value
	attendee := attendeeProperties[0].Value
	recipient := attendee
	method := "REPLY"
	status := "2.0;Success"
	if f.matrixFreeBusyFault == "wrong-method" {
		method = "REQUEST"
	}
	if f.matrixFreeBusyFault == "wrong-recipient" {
		recipient = "mailto:other@example.test"
		attendee = recipient
	}
	if f.matrixFreeBusyFault == "bad-status" {
		status = "3.7;Invalid calendar user"
	}
	if f.matrixFreeBusyFault == "wrong-uid" {
		uid = "wrong-freebusy@caldavtest.local"
	}
	var periods []strictSchedulingMatrixPeriod
	if f.matrixFreeBusyFault != "missing-period" {
		for candidate, body := range f.objects {
			if !strings.HasPrefix(candidate, "/calendars/bob/") || len(strictSchedulingMatrixProperties(body, "VEVENT", "ORGANIZER")) != 0 {
				continue
			}
			starts := strictSchedulingMatrixProperties(body, "VEVENT", "DTSTART")
			ends := strictSchedulingMatrixProperties(body, "VEVENT", "DTEND")
			if len(starts) != 1 || len(ends) != 1 {
				continue
			}
			transparent := false
			for _, property := range strictSchedulingMatrixProperties(body, "VEVENT", "TRANSP") {
				transparent = transparent || strings.EqualFold(property.Value, "TRANSPARENT")
			}
			if transparent {
				continue
			}
			start, startErr := time.Parse("20060102T150405Z", starts[0].Value)
			end, endErr := time.Parse("20060102T150405Z", ends[0].Value)
			if startErr != nil || endErr != nil {
				continue
			}
			if start.Before(queryStart) {
				start = queryStart
			}
			if end.After(queryEnd) {
				end = queryEnd
			}
			if start.Before(end) {
				periods = append(periods, strictSchedulingMatrixPeriod{start: start, end: end})
			}
		}
	}
	if f.matrixExtraFreeBusy {
		start, _ := time.Parse("20060102T150405Z", "20260202T110000Z")
		end, _ := time.Parse("20060102T150405Z", "20260202T120000Z")
		periods = append(periods, strictSchedulingMatrixPeriod{start: start, end: end})
	}
	sort.Slice(periods, func(i, j int) bool { return periods[i].start.Before(periods[j].start) })
	var reply strings.Builder
	reply.WriteString("BEGIN:VCALENDAR\r\nMETHOD:" + method + "\r\nVERSION:2.0\r\nPRODID:-//caldavtest//EN\r\n")
	reply.WriteString("BEGIN:VFREEBUSY\r\nUID:" + uid + "\r\nDTSTAMP:20260202T000000Z\r\n")
	reply.WriteString("DTSTART:" + startProperties[0].Value + "\r\nDTEND:" + endProperties[0].Value + "\r\n")
	reply.WriteString("ORGANIZER:" + organizer + "\r\nATTENDEE:" + attendee + "\r\n")
	for _, period := range periods {
		reply.WriteString("FREEBUSY:" + period.start.Format("20060102T150405Z") + "/" + period.end.Format("20060102T150405Z") + "\r\n")
	}
	reply.WriteString("END:VFREEBUSY\r\nEND:VCALENDAR\r\n")
	body := []byte(reply.String())
	if f.matrixNormalize {
		body = strictSchedulingMatrixFakeNormalize(body)
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(200)
	_, _ = fmt.Fprintf(w, `<C:schedule-response xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><C:response><C:recipient><D:href>%s</D:href></C:recipient><C:request-status>%s</C:request-status>`, xmlEsc(recipient), xmlEsc(status))
	if f.matrixFreeBusyFault != "missing-data" {
		_, _ = fmt.Fprintf(w, `<C:calendar-data>%s</C:calendar-data>`, xmlEsc(string(body)))
	}
	_, _ = fmt.Fprint(w, `</C:response></C:schedule-response>`)
	return true
}

func strictSchedulingMatrixReferenceValues(body []byte, component, wanted string) []string {
	var values []string
	depth := 0
	current := ""
	for _, line := range ical.Unfold(string(body)) {
		trimmed := strings.TrimSpace(line)
		upper := strings.ToUpper(trimmed)
		if strings.HasPrefix(upper, "BEGIN:") {
			depth++
			if depth == 2 {
				current = strings.ToUpper(strings.TrimSpace(trimmed[len("BEGIN:"):]))
			}
			continue
		}
		if strings.HasPrefix(upper, "END:") {
			if depth == 2 {
				current = ""
			}
			depth--
			continue
		}
		if component == "VCALENDAR" && depth != 1 || component != "VCALENDAR" && depth != 2 || current != component && component != "VCALENDAR" {
			continue
		}
		name, value, found := strings.Cut(trimmed, ":")
		if !found {
			continue
		}
		name = strings.SplitN(name, ";", 2)[0]
		if strings.EqualFold(name, wanted) {
			values = append(values, value)
		}
	}
	return values
}

func TestStrictSchedulingMatrixSourceReference(t *testing.T) {
	for _, component := range []string{"VEVENT", "VTODO"} {
		for _, attendee := range []string{"", "mailto:alice@example.test"} {
			body := strictSchedulingMatrixSourceBody(component, "uid", "mailto:bob@example.test", attendee, "Reference")
			if values := strictSchedulingMatrixReferenceValues(body, "VCALENDAR", "METHOD"); len(values) != 0 {
				t.Errorf("%s source contains METHOD", component)
			}
			for _, name := range []string{"UID", "SEQUENCE", "DTSTAMP", "DTSTART", "SUMMARY", "ORGANIZER"} {
				if values := strictSchedulingMatrixReferenceValues(body, component, name); len(values) != 1 {
					t.Errorf("%s source %s values = %q", component, name, values)
				}
			}
			attendees := strictSchedulingMatrixReferenceValues(body, component, "ATTENDEE")
			wantAttendees := 0
			if attendee != "" {
				wantAttendees = 1
			}
			if len(attendees) != wantAttendees {
				t.Errorf("%s source ATTENDEE count = %d, want %d", component, len(attendees), wantAttendees)
			}
			if component == "VTODO" {
				if len(strictSchedulingMatrixReferenceValues(body, component, "PRIORITY")) != 1 || len(strictSchedulingMatrixReferenceValues(body, component, "DUE")) != 1 {
					t.Error("VTODO source lacks PRIORITY or DUE")
				}
			} else if len(strictSchedulingMatrixReferenceValues(body, component, "DTEND")) != 1 {
				t.Error("VEVENT source lacks DTEND")
			}
		}
	}
	request := strictSchedulingMatrixFreeBusyRequest("freebusy-uid", "mailto:alice@example.test", "mailto:bob@example.test")
	if values := strictSchedulingMatrixReferenceValues(request, "VCALENDAR", "METHOD"); len(values) != 1 || values[0] != "REQUEST" {
		t.Errorf("free-busy request METHOD = %q", values)
	}
	for _, name := range []string{"UID", "DTSTAMP", "DTSTART", "DTEND", "ORGANIZER", "ATTENDEE"} {
		if values := strictSchedulingMatrixReferenceValues(request, "VFREEBUSY", name); len(values) != 1 {
			t.Errorf("free-busy request %s values = %q", name, values)
		}
	}
	for _, name := range []string{"FREEBUSY", "SEQUENCE", "REQUEST-STATUS"} {
		if values := strictSchedulingMatrixReferenceValues(request, "VFREEBUSY", name); len(values) != 0 {
			t.Errorf("free-busy request contains forbidden %s", name)
		}
	}
}

func strictSchedulingMatrixReferenceMessage(t *testing.T, component, method string) []byte {
	t.Helper()
	body := strictSchedulingMatrixSourceBody(component, "uid", "mailto:bob@example.test", "mailto:alice@example.test", "Reference")
	body, _ = strictForceSendRewrite(body, true)
	target := strictAllowedChangeTarget{component: component}
	body, _ = strictAllowedChangeEditProperty(body, strictAllowedChangeTarget{component: "VCALENDAR"}, "METHOD", "add", method)
	if method == "ADD" || method == "CANCEL" {
		body, _ = strictAllowedChangeEditProperty(body, target, "SEQUENCE", "modify", "1")
	}
	if method == "CANCEL" {
		body, _ = strictAllowedChangeEditProperty(body, target, "STATUS", "add", "CANCELLED")
	}
	if method == "REPLY" {
		body, _ = strictForceSendSetParameter(body, "ATTENDEE", "mailto:alice@example.test", "PARTSTAT", "ACCEPTED")
	}
	return body
}

func TestStrictSchedulingMatrixMessageConstraints(t *testing.T) {
	for _, component := range []string{"VEVENT", "VTODO"} {
		for _, method := range []string{"REQUEST", "REPLY", "ADD", "CANCEL"} {
			t.Run(component+" "+method, func(t *testing.T) {
				body := strictSchedulingMatrixReferenceMessage(t, component, method)
				partstat := ""
				if method == "REPLY" {
					partstat = "ACCEPTED"
				}
				result := runStrictHelper(t, func(ht *harness.T) {
					if got := strictSchedulingMatrixVerifyMessage(ht, "reference", body, component, "uid", "mailto:bob@example.test", "mailto:alice@example.test", []string{method}, partstat); got != method {
						t.Errorf("method = %q, want %s", got, method)
					}
				})
				if result.Status != harness.StatusPass {
					t.Fatalf("valid message failed: %s", result.Detail)
				}
			})
		}
	}
	for _, probe := range []struct {
		name      string
		component string
		method    string
		mutate    func([]byte) []byte
	}{
		{name: "REQUEST missing SUMMARY", component: "VEVENT", method: "REQUEST", mutate: func(body []byte) []byte {
			body, _ = strictAllowedChangeEditProperty(body, strictAllowedChangeTarget{component: "VEVENT"}, "SUMMARY", "remove", "")
			return body
		}},
		{name: "ADD zero SEQUENCE", component: "VEVENT", method: "ADD", mutate: func(body []byte) []byte {
			body, _ = strictAllowedChangeEditProperty(body, strictAllowedChangeTarget{component: "VEVENT"}, "SEQUENCE", "modify", "0")
			return body
		}},
		{name: "CANCEL wrong STATUS", component: "VTODO", method: "CANCEL", mutate: func(body []byte) []byte {
			body, _ = strictAllowedChangeEditProperty(body, strictAllowedChangeTarget{component: "VTODO"}, "STATUS", "modify", "CONFIRMED")
			return body
		}},
		{name: "VTODO missing PRIORITY", component: "VTODO", method: "REQUEST", mutate: func(body []byte) []byte {
			body, _ = strictAllowedChangeEditProperty(body, strictAllowedChangeTarget{component: "VTODO"}, "PRIORITY", "remove", "")
			return body
		}},
		{name: "REPLY multiple attendees", component: "VEVENT", method: "REPLY", mutate: func(body []byte) []byte {
			body, _ = strictAgentInsertPropertyLine(body, strictAllowedChangeTarget{component: "VEVENT"}, "ATTENDEE:mailto:other@example.test")
			return body
		}},
	} {
		t.Run(probe.name, func(t *testing.T) {
			body := probe.mutate(strictSchedulingMatrixReferenceMessage(t, probe.component, probe.method))
			partstat := ""
			if probe.method == "REPLY" {
				partstat = "ACCEPTED"
			}
			result := runStrictHelper(t, func(ht *harness.T) {
				strictSchedulingMatrixVerifyMessage(ht, "invalid reference", body, probe.component, "uid", "mailto:bob@example.test", "mailto:alice@example.test", []string{probe.method}, partstat)
			})
			if result.Status != harness.StatusFail {
				t.Fatal("invalid message passed")
			}
		})
	}
}

func TestStrictSchedulingMatrixReplySequenceReference(t *testing.T) {
	request := strictSchedulingMatrixReferenceMessage(t, "VEVENT", "REQUEST")
	reply := strictSchedulingMatrixReferenceMessage(t, "VEVENT", "REPLY")
	reply, _ = strictAllowedChangeEditProperty(reply, strictAllowedChangeTarget{component: "VEVENT"}, "SEQUENCE", "modify", "1")
	result := runStrictHelper(t, func(ht *harness.T) {
		strictSchedulingMatrixExpectReplySequence(ht, "reply sequence", reply, request, "VEVENT")
	})
	if result.Status != harness.StatusFail {
		t.Fatal("mismatched nonzero REPLY SEQUENCE passed")
	}
	reply, _ = strictAllowedChangeEditProperty(reply, strictAllowedChangeTarget{component: "VEVENT"}, "SEQUENCE", "modify", "0")
	result = runStrictHelper(t, func(ht *harness.T) {
		strictSchedulingMatrixExpectReplySequence(ht, "reply sequence", reply, request, "VEVENT")
	})
	if result.Status != harness.StatusPass {
		t.Fatalf("zero REPLY SEQUENCE failed: %s", result.Detail)
	}
}

func TestStrictSchedulingMatrixCoverageReference(t *testing.T) {
	at := func(value string) time.Time {
		parsed, err := time.Parse("20060102T150405Z", value)
		if err != nil {
			t.Fatal(err)
		}
		return parsed
	}
	start := at("20260202T090000Z")
	end := at("20260202T100000Z")
	for _, probe := range []struct {
		name    string
		periods []strictSchedulingMatrixPeriod
		want    bool
	}{
		{name: "split", periods: []strictSchedulingMatrixPeriod{{start: start, end: at("20260202T093000Z")}, {start: at("20260202T093000Z"), end: end}}, want: true},
		{name: "merged with extra", periods: []strictSchedulingMatrixPeriod{{start: at("20260202T080000Z"), end: at("20260202T110000Z")}, {start: at("20260202T120000Z"), end: at("20260202T130000Z")}}, want: true},
		{name: "gap", periods: []strictSchedulingMatrixPeriod{{start: start, end: at("20260202T093000Z")}, {start: at("20260202T093100Z"), end: end}}, want: false},
		{name: "missing", periods: nil, want: false},
	} {
		t.Run(probe.name, func(t *testing.T) {
			if got := strictSchedulingMatrixCover(probe.periods, start, end); got != probe.want {
				t.Fatalf("coverage = %v, want %v", got, probe.want)
			}
		})
	}
}

func TestStrictSchedulingMatrixSuccessfulStatus(t *testing.T) {
	for _, probe := range []struct {
		code string
		want bool
	}{
		{code: "1.0", want: false},
		{code: "1.1", want: true},
		{code: "1.2", want: true},
		{code: "2.0", want: true},
		{code: "2.3", want: true},
		{code: "3.7", want: false},
		{code: "invalid", want: false},
	} {
		if got := strictSchedulingMatrixSuccessfulStatus(probe.code); got != probe.want {
			t.Errorf("status %q = %v, want %v", probe.code, got, probe.want)
		}
	}
}
