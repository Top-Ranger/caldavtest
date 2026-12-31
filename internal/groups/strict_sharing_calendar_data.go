package groups

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

const (
	strictSharingCalendarRedundantID = "20260203T090000Z"
	strictSharingCalendarSharedID    = "20260204T090000Z"
)

type strictSharingCalendarComponentInput struct {
	transp string
	alarms [][]string
}

type strictSharingCalendarUserInput struct {
	master    strictSharingCalendarComponentInput
	redundant strictSharingCalendarComponentInput
	shared    strictSharingCalendarComponentInput
}

type strictSharingCalendarProfile struct {
	name   string
	mode   string
	owner  strictSharingCalendarUserInput
	sharee strictSharingCalendarUserInput
}

type strictSharingCalendarComponentData struct {
	transp string
	alarms []string
}

func strictSharingCalendarAlarm(action, description, trigger string, attach bool) []string {
	lines := []string{"BEGIN:VALARM", "ACTION:" + action}
	if action == "DISPLAY" || action == "EMAIL" {
		lines = append(lines, "DESCRIPTION:"+description)
	}
	if attach {
		lines = append(lines, "ATTACH;FMTTYPE=audio/basic:https://example.test/alarm.au")
	}
	return append(lines, "TRIGGER"+trigger, "END:VALARM")
}

func strictSharingCalendarInput(transp string, alarms ...[]string) strictSharingCalendarComponentInput {
	return strictSharingCalendarComponentInput{transp: transp, alarms: alarms}
}

func strictSharingCalendarProfiles() []strictSharingCalendarProfile {
	return []strictSharingCalendarProfile{
		{
			name: "display-relative", mode: "read",
			owner: strictSharingCalendarUserInput{
				master:    strictSharingCalendarInput("OPAQUE", strictSharingCalendarAlarm("DISPLAY", "Owner master alarm", ":-PT15M", false)),
				redundant: strictSharingCalendarInput("OPAQUE", strictSharingCalendarAlarm("DISPLAY", "Owner redundant alarm", ":-PT10M", false)),
				shared:    strictSharingCalendarInput("OPAQUE", strictSharingCalendarAlarm("DISPLAY", "Owner shared alarm", ":-PT5M", false)),
			},
			sharee: strictSharingCalendarUserInput{
				master:    strictSharingCalendarInput("TRANSPARENT", strictSharingCalendarAlarm("DISPLAY", "Sharee master alarm", ":-PT20M", false)),
				redundant: strictSharingCalendarInput("TRANSPARENT", strictSharingCalendarAlarm("DISPLAY", "Sharee redundant alarm", ":-PT25M", false)),
				shared:    strictSharingCalendarInput("TRANSPARENT", strictSharingCalendarAlarm("DISPLAY", "Sharee shared alarm", ":-PT30M", false)),
			},
		},
		{
			name: "audio-multiple", mode: "read-write",
			owner: strictSharingCalendarUserInput{
				master: strictSharingCalendarInput("TRANSPARENT",
					strictSharingCalendarAlarm("AUDIO", "Owner audio alarm", ";VALUE=DATE-TIME:20260202T084500Z", true),
					strictSharingCalendarAlarm("DISPLAY", "Owner master alarm", ":-PT15M", false)),
				redundant: strictSharingCalendarInput("TRANSPARENT", strictSharingCalendarAlarm("AUDIO", "Owner redundant alarm", ";VALUE=DATE-TIME:20260203T084500Z", true)),
				shared:    strictSharingCalendarInput("TRANSPARENT", strictSharingCalendarAlarm("DISPLAY", "Owner shared alarm", ";RELATED=END:PT5M", false)),
			},
			sharee: strictSharingCalendarUserInput{
				master: strictSharingCalendarInput("OPAQUE",
					strictSharingCalendarAlarm("AUDIO", "Sharee audio alarm", ";VALUE=DATE-TIME:20260202T083000Z", true),
					strictSharingCalendarAlarm("DISPLAY", "Sharee master alarm", ":-PT20M", false)),
				redundant: strictSharingCalendarInput("OPAQUE", strictSharingCalendarAlarm("DISPLAY", "Sharee redundant alarm", ":-PT25M", false)),
				shared:    strictSharingCalendarInput("OPAQUE", strictSharingCalendarAlarm("AUDIO", "Sharee shared alarm", ";VALUE=DATE-TIME:20260204T084500Z", true)),
			},
		},
	}
}

func strictSharingCalendarAppendComponent(lines []string, uid, recurrenceID, start, end, summary string, master bool, input strictSharingCalendarComponentInput) []string {
	lines = append(lines, "BEGIN:VEVENT", "UID:"+uid, "DTSTAMP:20260101T000000Z")
	if recurrenceID != "" {
		lines = append(lines, "RECURRENCE-ID:"+recurrenceID)
	}
	lines = append(lines, "DTSTART:"+start, "DTEND:"+end)
	if master {
		lines = append(lines, "RRULE:FREQ=DAILY;COUNT=4")
	}
	lines = append(lines, "SUMMARY:"+summary)
	if input.transp != "" {
		lines = append(lines, "TRANSP:"+input.transp)
	}
	for _, alarm := range input.alarms {
		lines = append(lines, alarm...)
	}
	return append(lines, "END:VEVENT")
}

func strictSharingCalendarBody(profile string, user strictSharingCalendarUserInput) []byte {
	uid := "share-19h-9-" + profile + "@caldavtest.local"
	lines := []string{"BEGIN:VCALENDAR", "VERSION:2.0", "PRODID:-//caldavtest//EN"}
	lines = strictSharingCalendarAppendComponent(lines, uid, "", "20260202T090000Z", "20260202T100000Z", "Shared master", true, user.master)
	lines = strictSharingCalendarAppendComponent(lines, uid, strictSharingCalendarRedundantID, "20260203T090000Z", "20260203T100000Z", "Shared master", false, user.redundant)
	lines = strictSharingCalendarAppendComponent(lines, uid, strictSharingCalendarSharedID, "20260204T090000Z", "20260204T100000Z", "Shared override", false, user.shared)
	return ical.Serialize(append(lines, "END:VCALENDAR"))
}

func strictSharingCalendarAlarmSignature(block []string) string {
	var parts []string
	for _, line := range block[1 : len(block)-1] {
		name, value, parameters := strictAllowedChangeLineProperty(line)
		keys := make([]string, 0, len(parameters)-1)
		for i := 1; i < len(parameters); i++ {
			keys = append(keys, strings.ToUpper(parameters[i]))
		}
		sort.Strings(keys)
		normalized := strings.TrimSpace(value)
		if name != "DESCRIPTION" && name != "ATTACH" {
			normalized = strings.ToUpper(normalized)
		}
		parts = append(parts, name+strings.Join(keys, "")+":"+normalized)
	}
	sort.Strings(parts)
	return strings.Join(parts, "|")
}

func strictSharingCalendarComponents(body []byte) map[string]strictSharingCalendarComponentData {
	lines := ical.Unfold(string(body))
	frames := strictAllowedChangeFrames(lines)
	components := map[string]strictSharingCalendarComponentData{}
	for _, frame := range frames {
		if frame.name != "VEVENT" {
			continue
		}
		data := strictSharingCalendarComponentData{}
		alarmDepth := 0
		for i := frame.start + 1; i < frame.end; i++ {
			upper := strings.ToUpper(strings.TrimSpace(lines[i]))
			if strings.HasPrefix(upper, "BEGIN:VALARM") {
				alarmDepth++
				continue
			}
			if strings.HasPrefix(upper, "END:VALARM") {
				alarmDepth--
				continue
			}
			if alarmDepth == 0 && strings.HasPrefix(upper, "TRANSP:") {
				_, value, _ := strictAllowedChangeLineProperty(lines[i])
				data.transp = strings.ToUpper(strings.TrimSpace(value))
			}
		}
		for _, alarm := range frames {
			if alarm.name == "VALARM" && alarm.start > frame.start && alarm.end < frame.end {
				data.alarms = append(data.alarms, strictSharingCalendarAlarmSignature(lines[alarm.start:alarm.end+1]))
			}
		}
		sort.Strings(data.alarms)
		components[frame.recurrenceID] = data
	}
	return components
}

func strictSharingCalendarExpected(user strictSharingCalendarUserInput) map[string]strictSharingCalendarComponentData {
	expected := map[string]strictSharingCalendarComponentData{}
	for recurrenceID, input := range map[string]strictSharingCalendarComponentInput{"": user.master, strictSharingCalendarRedundantID: user.redundant, strictSharingCalendarSharedID: user.shared} {
		data := strictSharingCalendarComponentData{transp: strings.ToUpper(input.transp)}
		for _, alarm := range input.alarms {
			data.alarms = append(data.alarms, strictSharingCalendarAlarmSignature(alarm))
		}
		sort.Strings(data.alarms)
		expected[recurrenceID] = data
	}
	return expected
}

func strictSharingCalendarContainsAlarms(actual, expected []string) bool {
	counts := map[string]int{}
	for _, signature := range actual {
		counts[signature]++
	}
	for _, signature := range expected {
		if counts[signature] == 0 {
			return false
		}
		counts[signature]--
	}
	return true
}

func strictSharingCalendarValidateCreator(t *harness.T, label, profile string, body []byte, user strictSharingCalendarUserInput) error {
	actual := strictSharingCalendarComponents(body)
	for recurrenceID, expected := range strictSharingCalendarExpected(user) {
		got, ok := actual[recurrenceID]
		if !ok {
			t.Errorf("%s missing component recurrence %q", label, recurrenceID)
			return fmt.Errorf("component missing")
		}
		if got.transp != expected.transp || !strictSharingCalendarContainsAlarms(got.alarms, expected.alarms) {
			t.Errorf("%s component %q TRANSP/VALARM = %+v, want %+v", label, recurrenceID, got, expected)
			return fmt.Errorf("per-user round-trip differs")
		}
	}
	uid := "share-19h-9-" + profile + "@caldavtest.local"
	for _, marker := range []strictSharingIsolationMarker{{name: "UID", value: uid}, {name: "DTSTAMP", value: "20260101T000000Z"}, {name: "RRULE", value: "FREQ=DAILY;COUNT=4"}, {name: "SUMMARY", value: "Shared master"}, {name: "SUMMARY", value: "Shared override"}, {name: "RECURRENCE-ID", value: strictSharingCalendarSharedID}} {
		if !strictSharingIsolationHasProperty(body, marker) {
			t.Errorf("%s changed shared identity marker %s:%s", label, marker.name, marker.value)
			return fmt.Errorf("shared identity changed")
		}
	}
	return nil
}

func strictSharingCalendarValidateShared(t *harness.T, label, profile string, body []byte) error {
	uid := "share-19h-9-" + profile + "@caldavtest.local"
	for _, marker := range []strictSharingIsolationMarker{{name: "UID", value: uid}, {name: "RRULE", value: "FREQ=DAILY;COUNT=4"}, {name: "SUMMARY", value: "Shared master"}, {name: "SUMMARY", value: "Shared override"}, {name: "RECURRENCE-ID", value: strictSharingCalendarSharedID}} {
		if !strictSharingIsolationHasProperty(body, marker) {
			t.Errorf("%s missing shared marker %s:%s", label, marker.name, marker.value)
			return fmt.Errorf("shared data missing")
		}
	}
	components := strictSharingCalendarComponents(body)
	if _, ok := components[strictSharingCalendarSharedID]; !ok {
		t.Errorf("%s missing shared-difference override", label)
		return fmt.Errorf("shared override missing")
	}
	if _, ok := components[strictSharingCalendarRedundantID]; ok {
		t.Notef("SHOULD: %s retained a sanitized redundant override", label)
	} else {
		t.Notef("SHOULD: %s eliminated the redundant override", label)
	}
	return nil
}

func strictSharingCalendarForbidUser(t *harness.T, label string, body []byte, user strictSharingCalendarUserInput, alarms bool) error {
	markers := []strictSharingIsolationMarker{{name: "TRANSP", value: user.master.transp}}
	for _, marker := range markers {
		if strictSharingIsolationHasProperty(body, marker) {
			t.Errorf("%s contained forbidden per-user data %s:%s", label, marker.name, marker.value)
			return fmt.Errorf("forbidden per-user data")
		}
	}
	if alarms {
		forbidden := map[string]bool{}
		for _, input := range []strictSharingCalendarComponentInput{user.master, user.redundant, user.shared} {
			for _, alarm := range input.alarms {
				forbidden[strictSharingCalendarAlarmSignature(alarm)] = true
			}
		}
		for recurrenceID, component := range strictSharingCalendarComponents(body) {
			for _, signature := range component.alarms {
				if forbidden[signature] {
					t.Errorf("%s contained forbidden per-user VALARM in component %q", label, recurrenceID)
					return fmt.Errorf("forbidden per-user alarm")
				}
			}
		}
	}
	return nil
}

func strictSharingCalendarNoteOwnerAlarms(t *harness.T, label string, body []byte) {
	for _, property := range strictICalProperties(body, "DESCRIPTION") {
		if strings.HasPrefix(strings.TrimSpace(property.Value), "Owner ") {
			t.Notef("SHOULD NOT: %s owner alarms propagated by default; recorded separately from the MUST isolation matrix in 19h.8a", label)
			return
		}
	}
}

func strictSharingCalendarGet(ctx context.Context, t *harness.T, cl *client.Client, path, label string) ([]byte, error) {
	response, err := strictSharingRequest(ctx, cl, "GET", path, nil, "")
	if err != nil {
		return nil, err
	}
	strictNoteStatus(t, label+" GET", response)
	if response.Status != http.StatusOK {
		t.Errorf("%s GET returned HTTP %d, want 200", label, response.Status)
		return nil, fmt.Errorf("GET returned HTTP %d", response.Status)
	}
	return response.Body, nil
}

func strictSharingCalendarReport(ctx context.Context, t *harness.T, cl *client.Client, collection, objectPath, label string) ([]byte, error) {
	response, err := strictSharingRequest(ctx, cl, "REPORT", collection, dav.MultigetBody("calendar-data", []string{objectPath}), "0")
	if err != nil {
		return nil, err
	}
	strictNoteStatus(t, label+" REPORT", response)
	if response.Status != http.StatusMultiStatus {
		t.Errorf("%s REPORT returned HTTP %d, want 207", label, response.Status)
		return nil, fmt.Errorf("REPORT returned HTTP %d", response.Status)
	}
	ms, err := dav.ParseMultistatus(response.Body)
	if err != nil {
		return nil, err
	}
	responseNode := strictResponse(t, ms, objectPath, label+" REPORT")
	if responseNode == nil || responseNode.Prop() == nil || responseNode.Prop().CalendarData == "" {
		t.Errorf("%s REPORT omitted calendar-data", label)
		return nil, fmt.Errorf("calendar-data missing")
	}
	return []byte(responseNode.Prop().CalendarData), nil
}

func strictSharingCalendarProfileRun(ctx context.Context, t *harness.T, env *strictSharingNotificationEnvironment, profile strictSharingCalendarProfile) error {
	name := "strict-sharing-calendar-data-" + profile.name
	calendar, err := strictAvailabilityCalendar(ctx, t, name, "VEVENT")
	if err != nil {
		return err
	}
	if err := strictSharingCalendarAllowed(ctx, t, calendar); err != nil {
		return err
	}
	ownerResources, err := strictSharingNotificationResources(ctx, t.Client, env.ownerNotifications)
	if err != nil {
		return err
	}
	shareeResources, err := strictSharingNotificationResources(ctx, t.Client2, env.shareeNotifications)
	if err != nil {
		return err
	}
	homeBaseline, err := strictSharingHomeBaseline(ctx, t, env.home)
	if err != nil {
		return err
	}
	flow := &strictSharingNotificationFlow{env: env, calendar: calendar, token: t.Fixtures.Path(name), ownerBaseline: strictSharingNotificationBaseline(ownerResources), shareeBaseline: strictSharingNotificationBaseline(shareeResources), ownerSeen: map[string]string{}, shareeSeen: map[string]string{}, ownerOwned: map[string]bool{}, shareeOwned: map[string]bool{}}
	defer func() {
		if flow.cleaned {
			return
		}
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := strictSharingFlowCleanup(cleanupCtx, t, flow); err != nil {
			t.Errorf("19h.9 %s deferred cleanup: %v", profile.name, err)
		}
	}()
	if err := strictSharingPostOwner(ctx, t, calendar, csShareBody(env.sharee, "Sharee", profile.mode), "19h.9 "+profile.name+" CS:share"); err != nil {
		return err
	}
	initialStatus, _, found, err := csInviteUserState(ctx, t, calendar, env.sharee)
	if err != nil {
		return err
	}
	if !found {
		t.Errorf("19h.9 %s owner invite omitted the sharee", profile.name)
		return fmt.Errorf("sharee invite missing")
	}
	if initialStatus != "invite-noresponse" && initialStatus != "invite-accepted" {
		return sharingUnsupported("accepted sharee mount is unavailable for initial status " + initialStatus)
	}
	invitation, _, err := strictSharingFindNotification(ctx, t.Client2, env.shareeNotifications, "invite-notification", initialStatus, flow.token, flow.shareeSeen, flow.shareeOwned)
	if err != nil {
		return err
	}
	if initialStatus == "invite-noresponse" {
		if err := strictSharingIsolationAcceptLabel(ctx, t, flow, invitation.uid, "19h.9 "+profile.name+" invite-reply accept"); err != nil {
			return err
		}
	} else {
		t.Notef("19h.9 %s server uses instant-accepted sharing", profile.name)
	}
	mount, err := strictSharingDiscoverMount(ctx, t, flow, homeBaseline)
	if err != nil {
		return err
	}
	flow.mount = mount.href
	ownerPath, err := strictSharingResolvePath(t.Client, "/", "/"+calendar)
	if err != nil {
		return err
	}
	mountPath, err := strictSharingResolvePath(t.Client2, flow.env.home, flow.mount)
	if err != nil {
		return err
	}
	ownerObject := strings.TrimSuffix(ownerPath, "/") + "/shared.ics"
	mountObject := strings.TrimSuffix(mountPath, "/") + "/shared.ics"
	if err := strictAvailabilityPut(ctx, t, calendar+"/shared.ics", strictSharingCalendarBody(profile.name, profile.owner), "19h.9 "+profile.name+" owner object"); err != nil {
		return err
	}
	body, err := strictSharingCalendarGet(ctx, t, t.Client, ownerObject, "19h.9 "+profile.name+" owner initial")
	if err != nil {
		return err
	}
	if err := strictSharingCalendarValidateCreator(t, "19h.9 "+profile.name+" owner initial", profile.name, body, profile.owner); err != nil {
		return err
	}
	body, err = strictSharingCalendarGet(ctx, t, t.Client2, mountObject, "19h.9 "+profile.name+" sharee initial")
	if err != nil {
		return err
	}
	if err := strictSharingCalendarValidateShared(t, "19h.9 "+profile.name+" sharee initial", profile.name, body); err != nil {
		return err
	}
	if err := strictSharingCalendarForbidUser(t, "19h.9 "+profile.name+" sharee initial", body, profile.owner, false); err != nil {
		return err
	}
	strictSharingCalendarNoteOwnerAlarms(t, "19h.9 "+profile.name+" sharee initial", body)
	body, err = strictSharingCalendarReport(ctx, t, t.Client2, mountPath, mountObject, "19h.9 "+profile.name+" sharee initial")
	if err != nil {
		return err
	}
	if err := strictSharingCalendarValidateShared(t, "19h.9 "+profile.name+" sharee initial REPORT", profile.name, body); err != nil {
		return err
	}
	if err := strictSharingIsolationPut(ctx, t, t.Client2, mountObject, strictSharingCalendarBody(profile.name, profile.sharee), "19h.9 "+profile.name+" sharee per-user", true); err != nil {
		return err
	}
	body, err = strictSharingCalendarGet(ctx, t, t.Client2, mountObject, "19h.9 "+profile.name+" sharee own")
	if err != nil {
		return err
	}
	if err := strictSharingCalendarValidateCreator(t, "19h.9 "+profile.name+" sharee own", profile.name, body, profile.sharee); err != nil {
		return err
	}
	if err := strictSharingCalendarForbidUser(t, "19h.9 "+profile.name+" sharee own", body, profile.owner, false); err != nil {
		return err
	}
	strictSharingCalendarNoteOwnerAlarms(t, "19h.9 "+profile.name+" sharee own", body)
	body, err = strictSharingCalendarReport(ctx, t, t.Client2, mountPath, mountObject, "19h.9 "+profile.name+" sharee own")
	if err != nil {
		return err
	}
	if err := strictSharingCalendarValidateCreator(t, "19h.9 "+profile.name+" sharee own REPORT", profile.name, body, profile.sharee); err != nil {
		return err
	}
	body, err = strictSharingCalendarGet(ctx, t, t.Client, ownerObject, "19h.9 "+profile.name+" owner preserved")
	if err != nil {
		return err
	}
	if err := strictSharingCalendarValidateCreator(t, "19h.9 "+profile.name+" owner preserved", profile.name, body, profile.owner); err != nil {
		return err
	}
	if err := strictSharingCalendarForbidUser(t, "19h.9 "+profile.name+" owner preserved", body, profile.sharee, true); err != nil {
		return err
	}
	body, err = strictSharingCalendarReport(ctx, t, t.Client, ownerPath, ownerObject, "19h.9 "+profile.name+" owner preserved")
	if err != nil {
		return err
	}
	if err := strictSharingCalendarValidateCreator(t, "19h.9 "+profile.name+" owner preserved REPORT", profile.name, body, profile.owner); err != nil {
		return err
	}
	if err := strictSharingCalendarForbidUser(t, "19h.9 "+profile.name+" owner preserved REPORT", body, profile.sharee, true); err != nil {
		return err
	}
	if err := strictSharingFlowCleanup(ctx, t, flow); err != nil {
		t.Errorf("19h.9 %s cleanup: %v", profile.name, err)
		return err
	}
	flow.cleaned = true
	return nil
}

func strictSharingCalendarDataRun(ctx context.Context, t *harness.T) error {
	env, err := strictSharingNotificationEnvironmentDiscover(ctx, t)
	if err != nil {
		return err
	}
	for _, profile := range strictSharingCalendarProfiles() {
		if err := strictSharingCalendarProfileRun(ctx, t, env, profile); err != nil {
			return err
		}
	}
	return nil
}
