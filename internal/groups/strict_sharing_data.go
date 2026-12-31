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
	strictSharingDataOwnerAlarm  = "Owner private alarm"
	strictSharingDataShareeAlarm = "Sharee private alarm"
)

type strictSharingDataProfile struct {
	name      string
	operation string
}

type strictSharingDataInput struct {
	uid         string
	dtstamp     string
	dtstart     string
	dtend       string
	summary     string
	location    string
	description string
	categories  string
	comment     string
	transp      string
	alarm       string
}

type strictSharingDataFixture struct {
	env       *strictSharingNotificationEnvironment
	profile   strictSharingDataProfile
	uid       string
	flow      *strictSharingNotificationFlow
	ownerPath string
	mountPath string
	cleaned   bool
}

type strictSharingDataView struct {
	wantTransp             string
	forbidTransp           string
	wantAlarmDescription   string
	forbidAlarmDescription string
	noteOwnerAlarms        bool
}

type strictSharingDataBodies struct {
	ownerGet     []byte
	shareeGet    []byte
	ownerReport  []byte
	shareeReport []byte
}

func strictSharingDataBaseline(uid string) strictSharingDataInput {
	return strictSharingDataInput{
		uid: uid, dtstamp: "20260101T000000Z", dtstart: "20260202T090000Z", dtend: "20260202T100000Z",
		summary: "Shared summary", location: "Old location", description: "Old description", categories: "ONE",
	}
}

func strictSharingDataUpdated(uid string) strictSharingDataInput {
	return strictSharingDataInput{
		uid: uid, dtstamp: "20260203T000000Z", dtstart: "20260203T110000Z", dtend: "20260203T120000Z",
		summary: "Updated summary", location: "New location", categories: "TWO,THREE", comment: "New comment",
	}
}

func strictSharingDataSimple(uid, summary string) strictSharingDataInput {
	return strictSharingDataInput{uid: uid, dtstamp: "20260101T000000Z", dtstart: "20260202T090000Z", dtend: "20260202T100000Z", summary: summary}
}

func strictSharingDataBody(input strictSharingDataInput) []byte {
	lines := []string{
		"BEGIN:VCALENDAR", "VERSION:2.0", "PRODID:-//caldavtest//EN",
		"BEGIN:VEVENT", "UID:" + input.uid, "DTSTAMP:" + input.dtstamp,
		"DTSTART:" + input.dtstart, "DTEND:" + input.dtend, "SUMMARY:" + input.summary,
	}
	for _, property := range []struct {
		name  string
		value string
	}{{"LOCATION", input.location}, {"DESCRIPTION", input.description}, {"CATEGORIES", input.categories}, {"COMMENT", input.comment}} {
		if property.value != "" {
			lines = append(lines, property.name+":"+property.value)
		}
	}
	if input.transp != "" {
		lines = append(lines, "TRANSP:"+input.transp)
	}
	if input.alarm != "" {
		lines = append(lines, strictSharingAttendeeAlarm(input.alarm)...)
	}
	lines = append(lines, "END:VEVENT", "END:VCALENDAR")
	return ical.Serialize(lines)
}

func strictSharingDataProjection(body []byte) []byte {
	lines := ical.Unfold(string(body))
	drop := map[int]bool{}
	for _, frame := range strictAllowedChangeFrames(lines) {
		if frame.name != "VALARM" {
			continue
		}
		for index := frame.start; index <= frame.end; index++ {
			drop[index] = true
		}
	}
	var out []string
	for index, line := range lines {
		name, _, _ := strictAllowedChangeLineProperty(line)
		if name == "TRANSP" || drop[index] || strings.TrimSpace(line) == "" {
			continue
		}
		out = append(out, line)
	}
	return ical.Serialize(out)
}

func strictSharingDataSameProjection(a, b []byte) bool {
	return ical.EqualUnordered(strictSharingDataProjection(a), strictSharingDataProjection(b))
}

func strictSharingDataInsertProperty(body []byte, insertion []string) ([]byte, error) {
	lines := ical.Unfold(string(body))
	frame, found := strictAllowedChangeFindFrame(lines, strictAllowedChangeTarget{component: "VEVENT"})
	if !found || strictAllowedChangeComponentCount(body, strictAllowedChangeTarget{component: "VEVENT"}) != 1 {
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

func strictSharingDataAppendAlarm(body []byte, description string) ([]byte, error) {
	lines := ical.Unfold(string(body))
	frame, found := strictAllowedChangeFindFrame(lines, strictAllowedChangeTarget{component: "VEVENT"})
	if !found || strictAllowedChangeComponentCount(body, strictAllowedChangeTarget{component: "VEVENT"}) != 1 {
		return nil, fmt.Errorf("expected exactly one VEVENT")
	}
	out := append([]string{}, lines[:frame.end]...)
	out = append(out, strictSharingAttendeeAlarm(description)...)
	out = append(out, lines[frame.end:]...)
	return ical.Serialize(out), nil
}

func strictSharingDataSetTransp(body []byte, value string) ([]byte, error) {
	target := strictAllowedChangeTarget{component: "VEVENT"}
	values, err := strictAllowedChangePropertyValues(body, target, "TRANSP")
	if err != nil {
		return nil, err
	}
	if len(values) == 0 {
		return strictSharingDataInsertProperty(body, []string{"TRANSP:" + value})
	}
	if len(values) != 1 {
		return nil, fmt.Errorf("stored view contains %d TRANSP properties", len(values))
	}
	return strictAllowedChangeEditProperty(body, target, "TRANSP", "modify", value)
}

func strictSharingDataEdit(body []byte, property, operation, value string) ([]byte, error) {
	if operation == "add" {
		return strictSharingDataInsertProperty(body, []string{property + ":" + value})
	}
	return strictAllowedChangeEditProperty(body, strictAllowedChangeTarget{component: "VEVENT"}, property, operation, value)
}

func strictSharingDataUpdatedBody(body []byte) ([]byte, error) {
	operations := []struct {
		property  string
		operation string
		value     string
	}{
		{"DTSTAMP", "modify", "20260203T000000Z"},
		{"DTSTART", "modify", "20260203T110000Z"},
		{"DTEND", "modify", "20260203T120000Z"},
		{"SUMMARY", "modify", "Updated summary"},
		{"LOCATION", "modify", "New location"},
		{"CATEGORIES", "modify", "TWO,THREE"},
		{"DESCRIPTION", "remove", ""},
		{"COMMENT", "add", "New comment"},
	}
	var err error
	for _, operation := range operations {
		body, err = strictSharingDataEdit(body, operation.property, operation.operation, operation.value)
		if err != nil {
			return nil, err
		}
	}
	return body, nil
}

func strictSharingDataExpectProperty(t *harness.T, label, name, value string, body []byte) bool {
	var want []string
	if value != "" {
		want = []string{value}
	}
	return strictAllowedChangeExpectProperty(t, label, body, strictAllowedChangeTarget{component: "VEVENT"}, name, want)
}

func strictSharingDataValidateView(t *harness.T, label string, body []byte, expected strictSharingDataInput, view strictSharingDataView) error {
	if count := strictAllowedChangeComponentCount(body, strictAllowedChangeTarget{component: "VEVENT"}); count != 1 {
		t.Errorf("%s VEVENT count = %d, want one", label, count)
		return fmt.Errorf("invalid VEVENT cardinality")
	}
	for _, property := range []struct {
		name  string
		value string
	}{
		{"UID", expected.uid}, {"DTSTAMP", expected.dtstamp}, {"DTSTART", expected.dtstart}, {"DTEND", expected.dtend},
		{"SUMMARY", expected.summary}, {"LOCATION", expected.location}, {"DESCRIPTION", expected.description},
		{"CATEGORIES", expected.categories}, {"COMMENT", expected.comment},
	} {
		if !strictSharingDataExpectProperty(t, label, property.name, property.value, body) {
			return fmt.Errorf("shared property %s differs", property.name)
		}
	}
	for _, name := range []string{"ORGANIZER", "ATTENDEE", "METHOD"} {
		if properties := strictICalProperties(body, name); len(properties) != 0 {
			t.Errorf("%s non-scheduling fixture contains %s", label, name)
			return fmt.Errorf("scheduling data entered the fixture")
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

func strictSharingDataReadPair(ctx context.Context, t *harness.T, fixture *strictSharingDataFixture, ownerObject, mountObject, label string, expected strictSharingDataInput, ownerView, shareeView strictSharingDataView, reports bool) (strictSharingDataBodies, error) {
	bodies := strictSharingDataBodies{}
	ownerBody, err := strictSharingCalendarGet(ctx, t, t.Client, ownerObject, label+" owner GET")
	if err != nil {
		return bodies, err
	}
	if err := strictSharingDataValidateView(t, label+" owner GET", ownerBody, expected, ownerView); err != nil {
		return bodies, err
	}
	bodies.ownerGet = ownerBody
	shareeBody, err := strictSharingCalendarGet(ctx, t, t.Client2, mountObject, label+" sharee GET")
	if err != nil {
		return bodies, err
	}
	if err := strictSharingDataValidateView(t, label+" sharee GET", shareeBody, expected, shareeView); err != nil {
		return bodies, err
	}
	bodies.shareeGet = shareeBody
	if !strictSharingDataSameProjection(ownerBody, shareeBody) {
		t.Errorf("%s shared projection differs between owner and sharee GET", label)
		return bodies, fmt.Errorf("owner and sharee shared data differ")
	}
	if !reports {
		return bodies, nil
	}
	ownerReport, err := strictSharingCalendarReport(ctx, t, t.Client, fixture.ownerPath, ownerObject, label+" owner REPORT")
	if err != nil {
		return bodies, err
	}
	if err := strictSharingDataValidateView(t, label+" owner REPORT", ownerReport, expected, ownerView); err != nil {
		return bodies, err
	}
	bodies.ownerReport = ownerReport
	shareeReport, err := strictSharingCalendarReport(ctx, t, t.Client2, fixture.mountPath, mountObject, label+" sharee REPORT")
	if err != nil {
		return bodies, err
	}
	if err := strictSharingDataValidateView(t, label+" sharee REPORT", shareeReport, expected, shareeView); err != nil {
		return bodies, err
	}
	bodies.shareeReport = shareeReport
	for _, pair := range []struct {
		label string
		a     []byte
		b     []byte
	}{{"owner and sharee REPORT", ownerReport, shareeReport}, {"owner GET and REPORT", ownerBody, ownerReport}, {"sharee GET and REPORT", shareeBody, shareeReport}} {
		if !strictSharingDataSameProjection(pair.a, pair.b) {
			t.Errorf("%s shared projection differs across %s", label, pair.label)
			return bodies, fmt.Errorf("shared projection differs across %s", pair.label)
		}
	}
	return bodies, nil
}

func strictSharingDataPut(ctx context.Context, t *harness.T, cl *client.Client, path string, body []byte, label string, created bool) error {
	response, err := cl.Do(ctx, client.Request{Method: "PUT", Path: path, Body: body, Headers: map[string]string{"Content-Type": "text/calendar; charset=utf-8"}, NoRedirect: true})
	if err != nil {
		return err
	}
	strictNoteStatus(t, label, response)
	valid := response.Status == http.StatusOK || response.Status == http.StatusNoContent
	if created {
		valid = response.Status == http.StatusCreated
	}
	if !valid {
		t.Errorf("%s returned HTTP %d, want the required 2xx status", label, response.Status)
		return fmt.Errorf("%s returned HTTP %d", label, response.Status)
	}
	return nil
}

func strictSharingDataExpectAbsent(ctx context.Context, t *harness.T, cl *client.Client, path, label string) error {
	if err := strictNotificationAbsent(ctx, cl, path); err != nil {
		t.Errorf("%s: %v", label, err)
		return err
	}
	return nil
}

func (fixture *strictSharingDataFixture) setup(ctx context.Context, t *harness.T) error {
	name := "strict-sharing-data-" + fixture.profile.name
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
	label := "19h.9c " + fixture.profile.name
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
	return nil
}

func (fixture *strictSharingDataFixture) cleanup(ctx context.Context, t *harness.T) error {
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

func strictSharingDataOverwriteViews(control bool) (strictSharingDataView, strictSharingDataView) {
	owner := strictSharingDataView{
		wantTransp: "OPAQUE", forbidTransp: "TRANSPARENT",
		wantAlarmDescription: strictSharingDataOwnerAlarm, forbidAlarmDescription: strictSharingDataShareeAlarm,
	}
	sharee := strictSharingDataView{forbidTransp: "OPAQUE", noteOwnerAlarms: true}
	if control {
		sharee.wantTransp = "TRANSPARENT"
		sharee.wantAlarmDescription = strictSharingDataShareeAlarm
	}
	return owner, sharee
}

func strictSharingDataCreate(ctx context.Context, t *harness.T, fixture *strictSharingDataFixture) error {
	label := "19h.9c create"
	expected := strictSharingDataBaseline(fixture.uid + "-create")
	expected.summary = "Created summary"
	expected.location = "Created location"
	expected.description = ""
	expected.categories = "CREATE"
	expected.comment = "Created comment"
	expected.transp = "TRANSPARENT"
	expected.alarm = strictSharingDataShareeAlarm
	ownerObject := strings.TrimSuffix(fixture.ownerPath, "/") + "/created.ics"
	mountObject := strings.TrimSuffix(fixture.mountPath, "/") + "/created.ics"
	if err := strictSharingDataExpectAbsent(ctx, t, t.Client, ownerObject, label+" owner preflight"); err != nil {
		return err
	}
	if err := strictSharingDataExpectAbsent(ctx, t, t.Client2, mountObject, label+" sharee preflight"); err != nil {
		return err
	}
	fixture.flow.attempted = append(fixture.flow.attempted, mountObject)
	if err := strictSharingDataPut(ctx, t, t.Client2, mountObject, strictSharingDataBody(expected), label+" PUT", true); err != nil {
		return err
	}
	ownerView := strictSharingDataView{forbidTransp: "TRANSPARENT", forbidAlarmDescription: strictSharingDataShareeAlarm}
	shareeView := strictSharingDataView{wantTransp: "TRANSPARENT", forbidTransp: "OPAQUE", wantAlarmDescription: strictSharingDataShareeAlarm}
	_, err := strictSharingDataReadPair(ctx, t, fixture, ownerObject, mountObject, label, expected, ownerView, shareeView, true)
	return err
}

func strictSharingDataOverwrite(ctx context.Context, t *harness.T, fixture *strictSharingDataFixture) error {
	label := "19h.9c overwrite"
	baseline := strictSharingDataBaseline(fixture.uid + "-overwrite")
	baseline.transp = "OPAQUE"
	baseline.alarm = strictSharingDataOwnerAlarm
	ownerObject := strings.TrimSuffix(fixture.ownerPath, "/") + "/overwrite.ics"
	mountObject := strings.TrimSuffix(fixture.mountPath, "/") + "/overwrite.ics"
	if err := strictAvailabilityPut(ctx, t, strings.TrimPrefix(ownerObject, "/"), strictSharingDataBody(baseline), label+" owner object"); err != nil {
		return err
	}
	ownerView, shareeView := strictSharingDataOverwriteViews(false)
	initial, err := strictSharingDataReadPair(ctx, t, fixture, ownerObject, mountObject, label+" initial", baseline, ownerView, shareeView, false)
	if err != nil {
		return err
	}
	controlBody, err := strictSharingDataSetTransp(initial.shareeGet, "TRANSPARENT")
	if err != nil {
		return err
	}
	controlBody, err = strictSharingDataAppendAlarm(controlBody, strictSharingDataShareeAlarm)
	if err != nil {
		return err
	}
	if err := strictSharingDataPut(ctx, t, t.Client2, mountObject, controlBody, label+" per-user control PUT", false); err != nil {
		return err
	}
	ownerView, shareeView = strictSharingDataOverwriteViews(true)
	control, err := strictSharingDataReadPair(ctx, t, fixture, ownerObject, mountObject, label+" control", baseline, ownerView, shareeView, true)
	if err != nil {
		return err
	}
	updatedBody, err := strictSharingDataUpdatedBody(control.shareeGet)
	if err != nil {
		return err
	}
	if err := strictSharingDataPut(ctx, t, t.Client2, mountObject, updatedBody, label+" shared update PUT", false); err != nil {
		return err
	}
	updated := strictSharingDataUpdated(fixture.uid + "-overwrite")
	_, err = strictSharingDataReadPair(ctx, t, fixture, ownerObject, mountObject, label+" updated", updated, ownerView, shareeView, true)
	return err
}

func strictSharingDataDelete(ctx context.Context, t *harness.T, fixture *strictSharingDataFixture) error {
	label := "19h.9c delete"
	deleteInput := strictSharingDataSimple(fixture.uid+"-delete", "Delete shared")
	keepInput := strictSharingDataSimple(fixture.uid+"-keep", "Keep shared")
	ownerDelete := strings.TrimSuffix(fixture.ownerPath, "/") + "/delete.ics"
	mountDelete := strings.TrimSuffix(fixture.mountPath, "/") + "/delete.ics"
	ownerKeep := strings.TrimSuffix(fixture.ownerPath, "/") + "/keep.ics"
	mountKeep := strings.TrimSuffix(fixture.mountPath, "/") + "/keep.ics"
	for _, object := range []struct {
		path  string
		input strictSharingDataInput
	}{{ownerDelete, deleteInput}, {ownerKeep, keepInput}} {
		if err := strictAvailabilityPut(ctx, t, strings.TrimPrefix(object.path, "/"), strictSharingDataBody(object.input), label+" owner fixture"); err != nil {
			return err
		}
	}
	zero := strictSharingDataView{}
	if _, err := strictSharingDataReadPair(ctx, t, fixture, ownerDelete, mountDelete, label+" initial delete", deleteInput, zero, zero, false); err != nil {
		return err
	}
	if _, err := strictSharingDataReadPair(ctx, t, fixture, ownerKeep, mountKeep, label+" initial keep", keepInput, zero, zero, false); err != nil {
		return err
	}
	response, err := t.Client2.Do(ctx, client.Request{Method: "DELETE", Path: mountDelete, NoRedirect: true})
	if err != nil {
		return err
	}
	strictNoteStatus(t, label+" shared object DELETE", response)
	if response.Status != http.StatusOK && response.Status != http.StatusNoContent {
		t.Errorf("%s shared object DELETE returned HTTP %d, want 200/204", label, response.Status)
		return fmt.Errorf("shared delete returned HTTP %d", response.Status)
	}
	if err := strictSharingDataExpectAbsent(ctx, t, t.Client, ownerDelete, label+" owner source absence"); err != nil {
		return err
	}
	if err := strictSharingDataExpectAbsent(ctx, t, t.Client2, mountDelete, label+" sharee source absence"); err != nil {
		return err
	}
	_, err = strictSharingDataReadPair(ctx, t, fixture, ownerKeep, mountKeep, label+" unrelated object preserved", keepInput, zero, zero, false)
	return err
}

func strictSharingDataProfileRun(ctx context.Context, t *harness.T, env *strictSharingNotificationEnvironment, profile strictSharingDataProfile) error {
	fixture := &strictSharingDataFixture{env: env, profile: profile}
	defer func() {
		if fixture.cleaned {
			return
		}
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := fixture.cleanup(cleanupCtx, t); err != nil {
			t.Errorf("19h.9c %s deferred cleanup: %v", profile.name, err)
		}
	}()
	if err := fixture.setup(ctx, t); err != nil {
		return err
	}
	var err error
	switch profile.operation {
	case "create":
		err = strictSharingDataCreate(ctx, t, fixture)
	case "overwrite":
		err = strictSharingDataOverwrite(ctx, t, fixture)
	case "delete":
		err = strictSharingDataDelete(ctx, t, fixture)
	default:
		err = fmt.Errorf("unknown shared-data operation %q", profile.operation)
	}
	if err != nil {
		return err
	}
	if err := fixture.cleanup(ctx, t); err != nil {
		t.Errorf("19h.9c %s cleanup: %v", profile.name, err)
		return err
	}
	return nil
}

func strictSharingDataRun(ctx context.Context, t *harness.T) error {
	env, err := strictSharingNotificationEnvironmentDiscover(ctx, t)
	if err != nil {
		return err
	}
	for _, profile := range []strictSharingDataProfile{{name: "create", operation: "create"}, {name: "overwrite", operation: "overwrite"}, {name: "delete", operation: "delete"}} {
		if err := strictSharingDataProfileRun(ctx, t, env, profile); err != nil {
			return err
		}
	}
	return nil
}
