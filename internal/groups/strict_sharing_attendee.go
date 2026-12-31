package groups

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

const (
	strictSharingAttendeeOwnerAlarm  = "Owner private alarm"
	strictSharingAttendeeShareeAlarm = "Sharee private alarm"
	strictSharingAttendeeOther       = "mailto:other@example.test"
)

type strictSharingAttendeeProfile struct {
	name   string
	listed bool
}

type strictSharingAttendeeFixture struct {
	env         *strictSharingNotificationEnvironment
	profile     strictSharingAttendeeProfile
	organizer   string
	other       string
	uid         string
	flow        *strictSharingNotificationFlow
	ownerPath   string
	mountPath   string
	ownerObject string
	mountObject string
	cleaned     bool
}

type strictSharingAttendeeView struct {
	shareePresent          bool
	partstat               string
	wantTransp             string
	forbidTransp           string
	wantAlarmDescription   string
	forbidAlarmDescription string
	noteOwnerAlarms        bool
}

type strictSharingAttendeeBodies struct {
	ownerGet  []byte
	shareeGet []byte
}

func strictSharingAttendeeLine(address, commonName, partstat string) string {
	return "ATTENDEE;CN=" + commonName + ";SCHEDULE-AGENT=CLIENT;PARTSTAT=" + partstat + ":" + address
}

func strictSharingAttendeeAlarm(description string) []string {
	return []string{"BEGIN:VALARM", "ACTION:DISPLAY", "DESCRIPTION:" + description, "TRIGGER:-PT15M", "END:VALARM"}
}

func strictSharingAttendeeBody(uid, organizer, sharee, other, transp, alarm string, listed, updated bool) []byte {
	lines := []string{
		"BEGIN:VCALENDAR", "VERSION:2.0", "PRODID:-//caldavtest//EN",
		"BEGIN:VEVENT", "UID:" + uid, "DTSTAMP:20260101T000000Z",
		"DTSTART:20260202T090000Z", "DTEND:20260202T100000Z",
		"ORGANIZER:" + organizer,
		strictSharingAttendeeLine(other, "Other", "ACCEPTED"),
	}
	if listed || updated {
		partstat := "NEEDS-ACTION"
		if updated {
			partstat = "ACCEPTED"
		}
		lines = append(lines, strictSharingAttendeeLine(sharee, "Sharee", partstat))
	}
	lines = append(lines, "SUMMARY:Shared attendee fixture")
	if transp != "" {
		lines = append(lines, "TRANSP:"+transp)
	}
	if alarm != "" {
		lines = append(lines, strictSharingAttendeeAlarm(alarm)...)
	}
	lines = append(lines, "END:VEVENT", "END:VCALENDAR")
	return ical.Serialize(lines)
}

func strictSharingAttendeeInsert(body []byte, insertion []string) ([]byte, error) {
	lines := ical.Unfold(string(body))
	frame, found := strictAllowedChangeFindFrame(lines, strictAllowedChangeTarget{component: "VEVENT"})
	if !found || strictSharingAttendeeComponentCount(body) != 1 {
		return nil, fmt.Errorf("expected exactly one VEVENT")
	}
	out := append([]string{}, lines[:frame.end]...)
	out = append(out, insertion...)
	out = append(out, lines[frame.end:]...)
	return ical.Serialize(out), nil
}

func strictSharingAttendeeInsertProperty(body []byte, insertion []string) ([]byte, error) {
	lines := ical.Unfold(string(body))
	frame, found := strictAllowedChangeFindFrame(lines, strictAllowedChangeTarget{component: "VEVENT"})
	if !found || strictSharingAttendeeComponentCount(body) != 1 {
		return nil, fmt.Errorf("expected exactly one VEVENT")
	}
	index := frame.end
	for i := frame.start + 1; i < frame.end; i++ {
		if strings.HasPrefix(strings.ToUpper(strings.TrimSpace(lines[i])), "BEGIN:") {
			index = i
			break
		}
	}
	out := append([]string{}, lines[:index]...)
	out = append(out, insertion...)
	out = append(out, lines[index:]...)
	return ical.Serialize(out), nil
}

func strictSharingAttendeeComponentCount(body []byte) int {
	return strictAllowedChangeComponentCount(body, strictAllowedChangeTarget{component: "VEVENT"})
}

func strictSharingAttendeeSetTransp(body []byte, value string) ([]byte, error) {
	target := strictAllowedChangeTarget{component: "VEVENT"}
	values, err := strictAllowedChangePropertyValues(body, target, "TRANSP")
	if err != nil {
		return nil, err
	}
	if len(values) == 0 {
		return strictSharingAttendeeInsertProperty(body, []string{"TRANSP:" + value})
	}
	if len(values) != 1 {
		return nil, fmt.Errorf("stored view contains %d TRANSP properties", len(values))
	}
	return strictAllowedChangeEditProperty(body, target, "TRANSP", "modify", value)
}

func strictSharingAttendeeAddressProperties(body []byte, name, address string) []strictICalProperty {
	var matched []strictICalProperty
	for _, property := range strictICalProperties(body, name) {
		if strings.EqualFold(strings.TrimSpace(property.Value), address) {
			matched = append(matched, property)
		}
	}
	return matched
}

func strictSharingAttendeeExpectParameter(t *harness.T, label, name, address, parameter, want string, properties []strictICalProperty) bool {
	if len(properties) != 1 {
		t.Errorf("%s %s %s count = %d, want one", label, name, address, len(properties))
		return false
	}
	got := properties[0].Parameters[strings.ToUpper(parameter)]
	if got != strings.ToUpper(want) {
		t.Errorf("%s %s %s parameter %s = %q, want %q", label, name, address, parameter, got, want)
		return false
	}
	return true
}

func strictSharingAttendeeValidateView(t *harness.T, label string, fixture *strictSharingAttendeeFixture, body []byte, view strictSharingAttendeeView) error {
	organizers := strictICalProperties(body, "ORGANIZER")
	if len(organizers) != 1 || strings.TrimSpace(organizers[0].Value) != fixture.organizer {
		t.Errorf("%s ORGANIZER changed: got %+v, want exactly %q", label, organizers, fixture.organizer)
		return fmt.Errorf("owner ORGANIZER changed")
	}
	wantAttendees := 1
	if view.shareePresent {
		wantAttendees++
	}
	if attendees := strictICalProperties(body, "ATTENDEE"); len(attendees) != wantAttendees {
		t.Errorf("%s ATTENDEE count = %d, want %d", label, len(attendees), wantAttendees)
		return fmt.Errorf("unexpected attendee cardinality")
	}
	other := strictSharingAttendeeAddressProperties(body, "ATTENDEE", fixture.other)
	if !strictSharingAttendeeExpectParameter(t, label, "ATTENDEE", fixture.other, "PARTSTAT", "ACCEPTED", other) ||
		!strictSharingAttendeeExpectParameter(t, label, "ATTENDEE", fixture.other, "CN", "Other", other) ||
		!strictSharingAttendeeExpectParameter(t, label, "ATTENDEE", fixture.other, "SCHEDULE-AGENT", "CLIENT", other) {
		return fmt.Errorf("other attendee changed")
	}
	sharee := strictSharingAttendeeAddressProperties(body, "ATTENDEE", fixture.env.sharee)
	if !view.shareePresent {
		if len(sharee) != 0 {
			t.Errorf("%s unlisted sharee ATTENDEE count = %d, want zero", label, len(sharee))
			return fmt.Errorf("sharee attendee appeared unexpectedly")
		}
	} else if !strictSharingAttendeeExpectParameter(t, label, "ATTENDEE", fixture.env.sharee, "PARTSTAT", view.partstat, sharee) ||
		!strictSharingAttendeeExpectParameter(t, label, "ATTENDEE", fixture.env.sharee, "CN", "Sharee", sharee) ||
		!strictSharingAttendeeExpectParameter(t, label, "ATTENDEE", fixture.env.sharee, "SCHEDULE-AGENT", "CLIENT", sharee) {
		return fmt.Errorf("sharee attendee changed incorrectly")
	}
	for _, marker := range []strictSharingIsolationMarker{
		{name: "UID", value: fixture.uid},
		{name: "DTSTAMP", value: "20260101T000000Z"},
		{name: "DTSTART", value: "20260202T090000Z"},
		{name: "DTEND", value: "20260202T100000Z"},
		{name: "SUMMARY", value: "Shared attendee fixture"},
	} {
		if !strictSharingIsolationHasProperty(body, marker) {
			t.Errorf("%s changed shared marker %s:%s", label, marker.name, marker.value)
			return fmt.Errorf("shared identity changed")
		}
	}
	components := strictSharingCalendarComponents(body)
	data, ok := components[""]
	if !ok {
		t.Errorf("%s omitted the VEVENT", label)
		return fmt.Errorf("VEVENT missing")
	}
	if view.wantTransp != "" && data.transp != strings.ToUpper(view.wantTransp) {
		t.Errorf("%s TRANSP = %q, want %q", label, data.transp, view.wantTransp)
		return fmt.Errorf("own TRANSP was not preserved")
	}
	if view.forbidTransp != "" && data.transp == strings.ToUpper(view.forbidTransp) {
		t.Errorf("%s leaked the other user's TRANSP:%s", label, view.forbidTransp)
		return fmt.Errorf("cross-user TRANSP leak")
	}
	if view.wantAlarmDescription != "" {
		expected := strictSharingCalendarAlarmSignature(strictSharingAttendeeAlarm(view.wantAlarmDescription))
		if !strictSharingCalendarContainsAlarms(data.alarms, []string{expected}) {
			t.Errorf("%s missing own VALARM %q", label, view.wantAlarmDescription)
			return fmt.Errorf("own VALARM was not preserved")
		}
	}
	if view.forbidAlarmDescription != "" {
		for _, property := range strictICalProperties(body, "DESCRIPTION") {
			if strings.TrimSpace(property.Value) == view.forbidAlarmDescription {
				t.Errorf("%s leaked the other user's VALARM %q", label, view.forbidAlarmDescription)
				return fmt.Errorf("cross-user VALARM leak")
			}
		}
	}
	if view.noteOwnerAlarms {
		strictSharingCalendarNoteOwnerAlarms(t, label, body)
	}
	return nil
}

func strictSharingAttendeeViews(fixture *strictSharingAttendeeFixture, control, updated bool) (strictSharingAttendeeView, strictSharingAttendeeView) {
	present := fixture.profile.listed || updated
	partstat := "NEEDS-ACTION"
	if updated {
		partstat = "ACCEPTED"
	}
	owner := strictSharingAttendeeView{
		shareePresent: present, partstat: partstat,
		wantTransp: "OPAQUE", forbidTransp: "TRANSPARENT",
		wantAlarmDescription: strictSharingAttendeeOwnerAlarm, forbidAlarmDescription: strictSharingAttendeeShareeAlarm,
	}
	sharee := strictSharingAttendeeView{
		shareePresent: present, partstat: partstat,
		forbidTransp: "OPAQUE", noteOwnerAlarms: true,
	}
	if control || updated {
		sharee.wantTransp = "TRANSPARENT"
		sharee.wantAlarmDescription = strictSharingAttendeeShareeAlarm
	}
	return owner, sharee
}

func strictSharingAttendeeReadPair(ctx context.Context, t *harness.T, fixture *strictSharingAttendeeFixture, label string, ownerView, shareeView strictSharingAttendeeView, reports bool) (strictSharingAttendeeBodies, error) {
	bodies := strictSharingAttendeeBodies{}
	ownerBody, err := strictSharingCalendarGet(ctx, t, t.Client, fixture.ownerObject, label+" owner GET")
	if err != nil {
		return bodies, err
	}
	if err := strictSharingAttendeeValidateView(t, label+" owner GET", fixture, ownerBody, ownerView); err != nil {
		return bodies, err
	}
	bodies.ownerGet = ownerBody
	shareeBody, err := strictSharingCalendarGet(ctx, t, t.Client2, fixture.mountObject, label+" sharee GET")
	if err != nil {
		return bodies, err
	}
	if err := strictSharingAttendeeValidateView(t, label+" sharee GET", fixture, shareeBody, shareeView); err != nil {
		return bodies, err
	}
	bodies.shareeGet = shareeBody
	if !reports {
		return bodies, nil
	}
	ownerReport, err := strictSharingCalendarReport(ctx, t, t.Client, fixture.ownerPath, fixture.ownerObject, label+" owner REPORT")
	if err != nil {
		return bodies, err
	}
	if err := strictSharingAttendeeValidateView(t, label+" owner REPORT", fixture, ownerReport, ownerView); err != nil {
		return bodies, err
	}
	shareeReport, err := strictSharingCalendarReport(ctx, t, t.Client2, fixture.mountPath, fixture.mountObject, label+" sharee REPORT")
	if err != nil {
		return bodies, err
	}
	if err := strictSharingAttendeeValidateView(t, label+" sharee REPORT", fixture, shareeReport, shareeView); err != nil {
		return bodies, err
	}
	return bodies, nil
}

func strictSharingAttendeePut(ctx context.Context, t *harness.T, cl *client.Client, path string, body []byte, label string) error {
	response, err := cl.Do(ctx, client.Request{Method: "PUT", Path: path, Body: body, Headers: map[string]string{"Content-Type": "text/calendar; charset=utf-8"}, NoRedirect: true})
	if err != nil {
		return err
	}
	strictNoteStatus(t, label, response)
	if response.Status != http.StatusOK && response.Status != http.StatusNoContent {
		t.Errorf("%s returned HTTP %d, want 200/204", label, response.Status)
		return fmt.Errorf("%s returned HTTP %d", label, response.Status)
	}
	return nil
}

func (fixture *strictSharingAttendeeFixture) setup(ctx context.Context, t *harness.T) error {
	name := "strict-sharing-attendee-" + fixture.profile.name
	calendar, err := strictAvailabilityCalendar(ctx, t, name, "VEVENT")
	if err != nil {
		return err
	}
	if err := strictSharingCalendarAllowed(ctx, t, calendar); err != nil {
		return err
	}
	ownerResources, err := strictSharingNotificationResources(ctx, t.Client, fixture.env.ownerNotifications)
	if err != nil {
		return err
	}
	shareeResources, err := strictSharingNotificationResources(ctx, t.Client2, fixture.env.shareeNotifications)
	if err != nil {
		return err
	}
	homeBaseline, err := strictSharingHomeBaseline(ctx, t, fixture.env.home)
	if err != nil {
		return err
	}
	flow := &strictSharingNotificationFlow{
		env: fixture.env, calendar: calendar, token: t.Fixtures.Path(name),
		ownerBaseline: strictSharingNotificationBaseline(ownerResources), shareeBaseline: strictSharingNotificationBaseline(shareeResources),
		ownerSeen: map[string]string{}, shareeSeen: map[string]string{}, ownerOwned: map[string]bool{}, shareeOwned: map[string]bool{},
	}
	fixture.flow = flow
	fixture.uid = flow.token + "@caldavtest.local"
	label := "19h.9b " + fixture.profile.name
	if err := strictSharingPostOwner(ctx, t, calendar, csShareBody(fixture.env.sharee, "Sharee", "read-write"), label+" CS:share"); err != nil {
		return err
	}
	initialStatus, _, found, err := csInviteUserState(ctx, t, calendar, fixture.env.sharee)
	if err != nil {
		return err
	}
	if !found {
		t.Errorf("%s owner invite omitted the sharee", label)
		return fmt.Errorf("sharee invite missing")
	}
	if initialStatus != "invite-noresponse" && initialStatus != "invite-accepted" {
		return sharingUnsupported("accepted sharee mount is unavailable for initial status " + initialStatus)
	}
	invitation, _, err := strictSharingFindNotification(ctx, t.Client2, fixture.env.shareeNotifications, "invite-notification", initialStatus, flow.token, flow.shareeSeen, flow.shareeOwned)
	if err != nil {
		t.Errorf("%s required invitation: %v", label, err)
		return err
	}
	if initialStatus == "invite-noresponse" {
		if err := strictSharingIsolationAcceptLabel(ctx, t, flow, invitation.uid, label+" invite-reply accept"); err != nil {
			return err
		}
	} else {
		t.Notef("%s server uses instant-accepted sharing", label)
	}
	mount, err := strictSharingDiscoverMount(ctx, t, flow, homeBaseline)
	if err != nil {
		return err
	}
	flow.mount = mount.href
	if err := strictSharingCheckResourceType(t, label+" mount", mount.resourcetype, false, true); err != nil {
		return err
	}
	status, access, found, err := csInviteUserState(ctx, t, calendar, fixture.env.sharee)
	if err != nil {
		return err
	}
	if !found || status != "invite-accepted" || access != "read-write" {
		t.Errorf("%s accepted invite state = status %q access %q found %v, want accepted read-write", label, status, access, found)
		return fmt.Errorf("read-write accepted share is unavailable")
	}
	fixture.ownerPath, err = strictSharingResolvePath(t.Client, "/", "/"+calendar)
	if err != nil {
		return err
	}
	fixture.mountPath, err = strictSharingResolvePath(t.Client2, fixture.env.home, mount.href)
	if err != nil {
		return err
	}
	fixture.ownerObject = strings.TrimSuffix(fixture.ownerPath, "/") + "/attendee.ics"
	fixture.mountObject = strings.TrimSuffix(fixture.mountPath, "/") + "/attendee.ics"
	return nil
}

func (fixture *strictSharingAttendeeFixture) cleanup(ctx context.Context, t *harness.T) error {
	if fixture.cleaned {
		return nil
	}
	if fixture.flow == nil {
		fixture.cleaned = true
		return nil
	}
	if err := strictSharingFlowCleanup(ctx, t, fixture.flow); err != nil {
		return err
	}
	fixture.flow.cleaned = true
	fixture.cleaned = true
	return nil
}

func strictSharingAttendeeProfileRun(ctx context.Context, t *harness.T, env *strictSharingNotificationEnvironment, organizer string, profile strictSharingAttendeeProfile) error {
	fixture := &strictSharingAttendeeFixture{env: env, profile: profile, organizer: organizer, other: strictSharingAttendeeOther}
	defer func() {
		if fixture.cleaned {
			return
		}
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := fixture.cleanup(cleanupCtx, t); err != nil {
			t.Errorf("19h.9b %s deferred cleanup: %v", profile.name, err)
		}
	}()
	if err := fixture.setup(ctx, t); err != nil {
		return err
	}
	label := "19h.9b " + profile.name
	ownerBody := strictSharingAttendeeBody(fixture.uid, organizer, env.sharee, fixture.other, "OPAQUE", strictSharingAttendeeOwnerAlarm, profile.listed, false)
	if err := strictAvailabilityPut(ctx, t, strings.TrimPrefix(fixture.ownerObject, "/"), ownerBody, label+" owner object"); err != nil {
		return err
	}
	ownerView, shareeView := strictSharingAttendeeViews(fixture, false, false)
	initial, err := strictSharingAttendeeReadPair(ctx, t, fixture, label+" initial", ownerView, shareeView, false)
	if err != nil {
		return err
	}
	controlBody, err := strictSharingAttendeeSetTransp(initial.shareeGet, "TRANSPARENT")
	if err != nil {
		return err
	}
	controlBody, err = strictSharingAttendeeInsert(controlBody, strictSharingAttendeeAlarm(strictSharingAttendeeShareeAlarm))
	if err != nil {
		return err
	}
	if err := strictSharingAttendeePut(ctx, t, t.Client2, fixture.mountObject, controlBody, label+" per-user control PUT"); err != nil {
		return err
	}
	ownerView, shareeView = strictSharingAttendeeViews(fixture, true, false)
	control, err := strictSharingAttendeeReadPair(ctx, t, fixture, label+" control", ownerView, shareeView, true)
	if err != nil {
		return err
	}
	var updated []byte
	if profile.listed {
		updated, err = strictForceSendSetParameter(control.shareeGet, "ATTENDEE", env.sharee, "PARTSTAT", "ACCEPTED")
	} else {
		updated, err = strictSharingAttendeeInsertProperty(control.shareeGet, []string{strictSharingAttendeeLine(env.sharee, "Sharee", "ACCEPTED")})
	}
	if err != nil {
		return err
	}
	if err := strictSharingAttendeePut(ctx, t, t.Client2, fixture.mountObject, updated, label+" attendee update PUT"); err != nil {
		return err
	}
	ownerView, shareeView = strictSharingAttendeeViews(fixture, true, true)
	if _, err := strictSharingAttendeeReadPair(ctx, t, fixture, label+" updated", ownerView, shareeView, true); err != nil {
		return err
	}
	if err := fixture.cleanup(ctx, t); err != nil {
		t.Errorf("%s cleanup: %v", label, err)
		return err
	}
	return nil
}

func strictSharingAttendeeRun(ctx context.Context, t *harness.T) error {
	env, err := strictSharingNotificationEnvironmentDiscover(ctx, t)
	if err != nil {
		return err
	}
	addresses, err := strictSharingOwnerAddresses(ctx, t)
	if err != nil {
		return err
	}
	if len(addresses) == 0 {
		return sharingUnsupported("owner calendar-user-address-set is empty")
	}
	organizer := addresses[0]
	if strings.ContainsAny(organizer, "\r\n") || strings.ContainsAny(env.sharee, "\r\n") {
		return fmt.Errorf("calendar user address contains a line break")
	}
	if strings.EqualFold(organizer, env.sharee) || strings.EqualFold(organizer, strictSharingAttendeeOther) || strings.EqualFold(env.sharee, strictSharingAttendeeOther) {
		return fmt.Errorf("owner, sharee, and other attendee addresses must be distinct")
	}
	for _, profile := range []strictSharingAttendeeProfile{{name: "listed-partstat", listed: true}, {name: "unlisted-add", listed: false}} {
		if err := strictSharingAttendeeProfileRun(ctx, t, env, organizer, profile); err != nil {
			return err
		}
	}
	return nil
}
