package groups

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"sort"
	"strings"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

type strictPrivateCommentClearingFixture struct {
	organizer             *strictPrivateCommentOrganizerFixture
	attendeeInbox         string
	attendeeInboxBaseline map[string][]byte
	attendeeTrackedInbox  map[string]bool
	cleaned               bool
}

func strictPrivateCommentClearingSetupError(t *harness.T, err error) error {
	var unavailable *strictPrivateEventsPublicUnavailable
	if errors.As(err, &unavailable) {
		return strictPrivateCommentsSetupError(err)
	}
	t.Errorf("19k.3 initial scheduling state snapshot: %v", err)
	return err
}

func strictPrivateCommentClearingSnapshot(ctx context.Context, t *harness.T, cl *client.Client, inbox, label string) (map[string][]byte, error) {
	state, err := strictPrivateCommentsSnapshotLabel(ctx, cl, inbox, "attendee Inbox")
	if err != nil {
		t.Errorf("%s attendee Inbox snapshot: %v", label, err)
		return nil, err
	}
	return state, nil
}

func strictPrivateCommentClearingDiff(t *harness.T, fixture *strictPrivateCommentClearingFixture, before, after map[string][]byte, label string) strictForceSendChanges {
	changes := strictForceSendDiff(t, before, after, func(href string) {
		fixture.attendeeTrackedInbox[href] = true
		t.Fixtures.Track(href)
	})
	if len(changes.changed) != 0 || len(changes.removed) != 0 {
		t.Errorf("%s changed or removed preexisting attendee messages: changed=%q removed=%q", label, changes.changed, changes.removed)
	}
	return changes
}

func strictPrivateCommentClearingLineMatches(line, attendee string) bool {
	parts := strictICalSplitUnquoted(line, ':')
	if len(parts) < 2 {
		return false
	}
	for _, candidate := range strictICalSplitUnquoted(parts[0], ';')[1:] {
		name, value, ok := strings.Cut(candidate, "=")
		if !ok || !strings.EqualFold(strings.TrimSpace(name), strictPrivateAttendeeCommentRef) {
			continue
		}
		value = strings.TrimSpace(value)
		if len(value) >= 2 && strings.HasPrefix(value, `"`) && strings.HasSuffix(value, `"`) {
			value = value[1 : len(value)-1]
		}
		if value == attendee {
			return true
		}
	}
	return false
}

func strictPrivateCommentClearingPropertyMatches(property strictPrivateCommentOrganizerProperty, attendee string) bool {
	for _, parameter := range property.parameters {
		if parameter.name == strictPrivateAttendeeCommentRef && parameter.value == attendee {
			return true
		}
	}
	return false
}

func strictPrivateCommentClearingRemoveReferences(body []byte, component, attendee string, removeComments bool) []byte {
	lines := ical.Unfold(string(body))
	remove := map[int]bool{}
	for _, frame := range strictAllowedChangeFrames(lines) {
		if frame.name != strings.ToUpper(component) || frame.recurrenceID != "" {
			continue
		}
		depth := 0
		for i := frame.start + 1; i < frame.end; i++ {
			trimmed := strings.TrimSpace(lines[i])
			upper := strings.ToUpper(trimmed)
			if strings.HasPrefix(upper, "BEGIN:") {
				depth++
				continue
			}
			if strings.HasPrefix(upper, "END:") {
				depth--
				continue
			}
			if depth != 0 {
				continue
			}
			name, value, _ := strictAllowedChangeLineProperty(lines[i])
			if name == "ATTENDEE" && strings.EqualFold(strings.TrimSpace(value), attendee) {
				remove[i] = true
			}
			if removeComments && name == strictPrivateAttendeeCommentProperty && strictPrivateCommentClearingLineMatches(lines[i], attendee) {
				remove[i] = true
			}
		}
	}
	if len(remove) == 0 {
		return body
	}
	filtered := make([]string, 0, len(lines)-len(remove))
	for i, line := range lines {
		if !remove[i] {
			filtered = append(filtered, line)
		}
	}
	return []byte(strings.Join(filtered, "\r\n"))
}

func strictPrivateCommentClearingPreviousStamp(body []byte, component string) (time.Time, error) {
	properties := strictPrivateCommentOrganizerProperties(body, component, strictPrivateAttendeeCommentProperty)
	if len(properties) != 1 {
		return time.Time{}, fmt.Errorf("previous attendee comment count = %d, want one", len(properties))
	}
	stamps := strictPrivateCommentOrganizerParameters(properties[0], strictPrivateAttendeeCommentDTSTAMP)
	if len(stamps) != 1 {
		return time.Time{}, fmt.Errorf("previous attendee comment DTSTAMP count = %d, want one", len(stamps))
	}
	stamp, err := time.Parse("20060102T150405Z", stamps[0].value)
	if err != nil {
		return time.Time{}, fmt.Errorf("previous attendee comment DTSTAMP is invalid: %w", err)
	}
	return stamp, nil
}

func strictPrivateCommentClearingVerify(t *harness.T, label string, body []byte, component, attendee string, previous, started, ended time.Time) bool {
	properties := strictPrivateCommentOrganizerProperties(body, component, strictPrivateAttendeeCommentProperty)
	if len(properties) != 1 {
		t.Errorf("%s cleared attendee comment count = %d, want one empty property", label, len(properties))
		return false
	}
	property := properties[0]
	valid := true
	if property.value != "" {
		t.Errorf("%s cleared attendee comment value = %q, want empty", label, property.value)
		valid = false
	}
	if len(property.parameters) != 2 {
		t.Errorf("%s cleared attendee comment parameter count = %d, want only DTSTAMP and ATTENDEE-REF", label, len(property.parameters))
		valid = false
	}
	stamps := strictPrivateCommentOrganizerParameters(property, strictPrivateAttendeeCommentDTSTAMP)
	if len(stamps) != 1 {
		t.Errorf("%s cleared attendee comment DTSTAMP count = %d, want one", label, len(stamps))
		valid = false
	} else {
		if stamps[0].quoted {
			t.Errorf("%s cleared attendee comment DTSTAMP is quoted", label)
			valid = false
		}
		stamp, ok := strictSchedulingMatrixUTC(t, label+" cleared attendee comment DTSTAMP", stamps[0].value)
		valid = valid && ok
		if ok && !stamp.After(previous) {
			t.Errorf("%s cleared attendee comment DTSTAMP = %s, want later than previous %s", label, stamps[0].value, previous.Format("20060102T150405Z"))
			valid = false
		}
		if ok && (stamp.Before(started) || stamp.After(ended)) {
			t.Errorf("%s cleared attendee comment DTSTAMP = %s, outside processing window %s..%s", label, stamps[0].value, started.Format("20060102T150405Z"), ended.Format("20060102T150405Z"))
			valid = false
		}
	}
	refs := strictPrivateCommentOrganizerParameters(property, strictPrivateAttendeeCommentRef)
	if len(refs) != 1 {
		t.Errorf("%s cleared attendee comment ATTENDEE-REF count = %d, want one", label, len(refs))
		valid = false
	} else {
		if !refs[0].quoted {
			t.Errorf("%s cleared attendee comment ATTENDEE-REF is not DQUOTE enclosed", label)
			valid = false
		}
		if refs[0].value != attendee {
			t.Errorf("%s cleared attendee comment ATTENDEE-REF = %q, want %q", label, refs[0].value, attendee)
			valid = false
		}
	}
	for _, parameter := range property.parameters {
		if parameter.name != strictPrivateAttendeeCommentDTSTAMP && parameter.name != strictPrivateAttendeeCommentRef {
			t.Errorf("%s cleared attendee comment retained optional parameter %s", label, parameter.name)
			valid = false
		}
	}
	return valid
}

func strictPrivateCommentClearingCanonicalProperty(property strictPrivateCommentOrganizerProperty) string {
	parameters := make([]string, 0, len(property.parameters))
	for _, parameter := range property.parameters {
		parameters = append(parameters, fmt.Sprintf("%s=%s:%t", parameter.name, parameter.value, parameter.quoted))
	}
	sort.Strings(parameters)
	return property.value + "\n" + strings.Join(parameters, "\n")
}

func strictPrivateCommentClearingCommentState(body []byte, component, attendee string) ([]string, []string) {
	matching := []string{}
	other := []string{}
	for _, property := range strictPrivateCommentOrganizerProperties(body, component, strictPrivateAttendeeCommentProperty) {
		canonical := strictPrivateCommentClearingCanonicalProperty(property)
		if strictPrivateCommentClearingPropertyMatches(property, attendee) {
			matching = append(matching, canonical)
		} else {
			other = append(other, canonical)
		}
	}
	sort.Strings(matching)
	sort.Strings(other)
	return matching, other
}

func strictPrivateCommentClearingVerifyRemoved(t *harness.T, label string, before, after []byte, object *strictPrivateCommentsObject, organizer, attendee string) bool {
	valid := strictSchedulingMatrixComponentShape(t, label, after, object.component, false)
	if values := strictPrivateCommentsComponentProperties(after, object.component, "UID"); len(values) != 1 || values[0].Value != object.uid {
		t.Errorf("%s UID values = %+v, want %s", label, values, object.uid)
		valid = false
	}
	if values := strictPrivateCommentsComponentProperties(after, object.component, "ORGANIZER"); len(values) != 1 || !strings.EqualFold(values[0].Value, organizer) {
		t.Errorf("%s ORGANIZER values = %+v, want %s", label, values, organizer)
		valid = false
	}
	for _, property := range strictPrivateCommentsComponentProperties(after, object.component, "ATTENDEE") {
		if strings.EqualFold(property.Value, attendee) {
			t.Errorf("%s removed ATTENDEE %s remains stored", label, attendee)
			valid = false
		}
	}
	_, beforeOther := strictPrivateCommentClearingCommentState(before, object.component, attendee)
	afterMatching, afterOther := strictPrivateCommentClearingCommentState(after, object.component, attendee)
	if len(afterMatching) != 0 {
		t.Errorf("%s attendee comments for removed reference %s remain stored: %d", label, attendee, len(afterMatching))
		valid = false
	}
	if !reflect.DeepEqual(beforeOther, afterOther) {
		t.Errorf("%s comments for unrelated attendee references changed during removal", label)
		valid = false
	}
	return valid
}

func strictPrivateCommentClearingVerifyCancel(t *harness.T, label string, body []byte, object *strictPrivateCommentsObject, organizer string) bool {
	valid := strictSchedulingMatrixComponentShape(t, label, body, object.component, true)
	methods := strictSchedulingMatrixTopLevelProperties(body, "METHOD")
	if len(methods) != 1 || !strings.EqualFold(methods[0].Value, "CANCEL") {
		t.Errorf("%s METHOD values = %+v, want one CANCEL", label, methods)
		valid = false
	}
	if versions := strictSchedulingMatrixTopLevelProperties(body, "VERSION"); len(versions) != 1 || versions[0].Value != "2.0" {
		t.Errorf("%s VERSION values = %+v, want one 2.0", label, versions)
		valid = false
	}
	if prodid := strictSchedulingMatrixTopLevelProperties(body, "PRODID"); len(prodid) != 1 || strings.TrimSpace(prodid[0].Value) == "" {
		t.Errorf("%s PRODID values = %+v, want one nonempty value", label, prodid)
		valid = false
	}
	if values := strictPrivateCommentsComponentProperties(body, object.component, "UID"); len(values) != 1 || values[0].Value != object.uid {
		t.Errorf("%s UID values = %+v, want %s", label, values, object.uid)
		valid = false
	}
	if values := strictPrivateCommentsComponentProperties(body, object.component, "ORGANIZER"); len(values) != 1 || !strings.EqualFold(values[0].Value, organizer) {
		t.Errorf("%s ORGANIZER values = %+v, want %s", label, values, organizer)
		valid = false
	}
	if properties := strictICalProperties(body, strictPrivateAttendeeCommentProperty); len(properties) != 0 {
		t.Errorf("%s attendee-bound CANCEL contains %d ATTENDEE-COMMENT properties, want none", label, len(properties))
		valid = false
	}
	attendees := strictPrivateCommentsComponentProperties(body, object.component, "ATTENDEE")
	t.Notef("%s CANCEL contains %d ATTENDEE properties; cardinality is profile-defined and not asserted", label, len(attendees))
	return valid
}

func strictPrivateCommentClearingCreate(ctx context.Context, t *harness.T, fixture *strictPrivateCommentClearingFixture, attendeeObject, organizerObject *strictPrivateCommentsObject, organizer string, comment strictPrivateCommentValue) error {
	label := "19k.3 " + attendeeObject.component + " comment creation"
	before, err := strictPrivateCommentClearingSnapshot(ctx, t, t.Client, fixture.attendeeInbox, label+" before")
	if err != nil {
		return err
	}
	if err := strictPrivateCommentOrganizerMutate(ctx, t, fixture.organizer, attendeeObject, organizerObject, organizer, fixture.organizer.comments.attendee, comment, false); err != nil {
		return err
	}
	after, err := strictPrivateCommentClearingSnapshot(ctx, t, t.Client, fixture.attendeeInbox, label+" after")
	if err != nil {
		return err
	}
	changes := strictPrivateCommentClearingDiff(t, fixture, before, after, label)
	if len(changes.added) != 0 {
		t.Errorf("%s produced %d unexpected attendee messages", label, len(changes.added))
		return fmt.Errorf("%s attendee Inbox changed", label)
	}
	return nil
}

func strictPrivateCommentClearingAttendeeBody(body []byte, component, attendee string) ([]byte, error) {
	updated, err := strictAllowedChangeEditProperty(body, strictAllowedChangeTarget{component: component}, strictPrivateCommentProperty, "remove", "")
	if err != nil {
		return nil, err
	}
	return strictForceSendSetParameter(updated, "ATTENDEE", attendee, "PARTSTAT", "ACCEPTED")
}

func strictPrivateCommentClearingClear(ctx context.Context, t *harness.T, fixture *strictPrivateCommentClearingFixture, attendeeObject, organizerObject *strictPrivateCommentsObject, organizer string) error {
	component := attendeeObject.component
	attendee := fixture.organizer.comments.attendee
	label := "19k.3 " + component + " comment clearing"
	beforeOrganizer, err := strictPrivateCommentOrganizerGet(ctx, t, t.Client2, organizerObject.absolute, label+" organizer before")
	if err != nil {
		return err
	}
	previous, err := strictPrivateCommentClearingPreviousStamp(beforeOrganizer, component)
	if err != nil {
		return err
	}
	beforeOrganizerInbox, err := strictPrivateCommentsOperationalSnapshot(ctx, t, fixture.organizer.comments, label+" organizer Inbox before")
	if err != nil {
		return err
	}
	beforeAttendeeInbox, err := strictPrivateCommentClearingSnapshot(ctx, t, t.Client, fixture.attendeeInbox, label+" attendee Inbox before")
	if err != nil {
		return err
	}
	updated, err := strictPrivateCommentClearingAttendeeBody(attendeeObject.body, component, attendee)
	if err != nil {
		return err
	}
	if err := strictForceSendWaitNextSecond(ctx); err != nil {
		return err
	}
	started := time.Now().UTC().Add(-time.Second)
	response, err := t.Fixtures.RequestNoRedirect(ctx, http.MethodPut, attendeeObject.path, updated, map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
	if err != nil {
		return err
	}
	strictNoteStatus(t, label+" attendee PUT", response)
	if response.Status != http.StatusOK && response.Status != http.StatusNoContent {
		t.Errorf("%s attendee PUT returned HTTP %d, want 200 or 204", label, response.Status)
		return fmt.Errorf("%s attendee PUT status differs", label)
	}
	stored, err := strictPrivateCommentsReadStored(ctx, t, attendeeObject, updated, organizer, attendee, nil, label+" attendee stored", "ACCEPTED")
	if err != nil {
		return err
	}
	afterOrganizerInbox, err := strictPrivateCommentsOperationalSnapshot(ctx, t, fixture.organizer.comments, label+" organizer Inbox after")
	if err != nil {
		return err
	}
	afterAttendeeInbox, err := strictPrivateCommentClearingSnapshot(ctx, t, t.Client, fixture.attendeeInbox, label+" attendee Inbox after")
	if err != nil {
		return err
	}
	afterOrganizer, err := strictPrivateCommentOrganizerGet(ctx, t, t.Client2, organizerObject.absolute, label+" organizer after")
	if err != nil {
		return err
	}
	ended := time.Now().UTC().Add(time.Second)
	organizerChanges := strictPrivateCommentsDiff(t, fixture.organizer.comments, beforeOrganizerInbox, afterOrganizerInbox, label)
	if len(organizerChanges.added) != 1 {
		t.Errorf("%s produced %d new organizer messages, want one normal REPLY", label, len(organizerChanges.added))
		return fmt.Errorf("%s clearing REPLY count differs", label)
	}
	attendeeChanges := strictPrivateCommentClearingDiff(t, fixture, beforeAttendeeInbox, afterAttendeeInbox, label)
	if len(attendeeChanges.added) != 0 {
		t.Errorf("%s produced %d unexpected attendee messages", label, len(attendeeChanges.added))
		return fmt.Errorf("%s attendee Inbox changed", label)
	}
	href := organizerChanges.added[0]
	if !strictPrivateCommentsVerifyReply(t, label+" normal REPLY", afterOrganizerInbox[href], attendeeObject, organizer, attendee, nil, "ACCEPTED") {
		return fmt.Errorf("%s clearing REPLY validation failed", label)
	}
	valid := strictSchedulingMatrixComponentShape(t, label+" organizer stored", afterOrganizer, component, false)
	valid = strictPrivateCommentsVerifyAddressProperties(t, label+" organizer stored", afterOrganizer, organizerObject, organizer, attendee, "") && valid
	valid = strictPrivateCommentClearingVerify(t, label+" organizer stored", afterOrganizer, component, attendee, previous, started, ended) && valid
	if !valid {
		return fmt.Errorf("%s cleared organizer comment validation failed", label)
	}
	attendeeObject.body = stored
	organizerObject.body = afterOrganizer
	return nil
}

func strictPrivateCommentClearingRemove(ctx context.Context, t *harness.T, fixture *strictPrivateCommentClearingFixture, organizerObject *strictPrivateCommentsObject, organizer string) error {
	component := organizerObject.component
	attendee := fixture.organizer.comments.attendee
	label := "19k.3 " + component + " attendee removal"
	updated := strictPrivateCommentClearingRemoveReferences(organizerObject.body, component, attendee, false)
	if !reflect.DeepEqual(strictPrivateCommentOrganizerProperties(updated, component, strictPrivateAttendeeCommentProperty), strictPrivateCommentOrganizerProperties(organizerObject.body, component, strictPrivateAttendeeCommentProperty)) {
		return fmt.Errorf("%s client fixture changed ATTENDEE-COMMENT while removing ATTENDEE", label)
	}
	beforeOrganizerInbox, err := strictPrivateCommentsOperationalSnapshot(ctx, t, fixture.organizer.comments, label+" organizer Inbox before")
	if err != nil {
		return err
	}
	beforeAttendeeInbox, err := strictPrivateCommentClearingSnapshot(ctx, t, t.Client, fixture.attendeeInbox, label+" attendee Inbox before")
	if err != nil {
		return err
	}
	response, err := t.Client2.Do(ctx, client.Request{Method: http.MethodPut, Path: organizerObject.absolute, Body: updated, Headers: map[string]string{"Content-Type": "text/calendar; charset=utf-8"}, NoRedirect: true})
	if err != nil {
		return err
	}
	strictNoteStatus(t, label+" organizer PUT", response)
	if response.Status != http.StatusOK && response.Status != http.StatusNoContent {
		t.Errorf("%s organizer PUT returned HTTP %d, want 200 or 204", label, response.Status)
		return fmt.Errorf("%s organizer PUT status differs", label)
	}
	afterOrganizer, err := strictPrivateCommentOrganizerGet(ctx, t, t.Client2, organizerObject.absolute, label+" organizer after")
	if err != nil {
		return err
	}
	afterOrganizerInbox, err := strictPrivateCommentsOperationalSnapshot(ctx, t, fixture.organizer.comments, label+" organizer Inbox after")
	if err != nil {
		return err
	}
	afterAttendeeInbox, err := strictPrivateCommentClearingSnapshot(ctx, t, t.Client, fixture.attendeeInbox, label+" attendee Inbox after")
	if err != nil {
		return err
	}
	organizerChanges := strictPrivateCommentsDiff(t, fixture.organizer.comments, beforeOrganizerInbox, afterOrganizerInbox, label)
	if len(organizerChanges.added) != 0 {
		t.Errorf("%s produced %d unexpected organizer messages", label, len(organizerChanges.added))
		return fmt.Errorf("%s organizer Inbox changed", label)
	}
	attendeeChanges := strictPrivateCommentClearingDiff(t, fixture, beforeAttendeeInbox, afterAttendeeInbox, label)
	if len(attendeeChanges.added) != 1 {
		t.Errorf("%s produced %d new attendee messages, want one CANCEL", label, len(attendeeChanges.added))
		return fmt.Errorf("%s CANCEL count differs", label)
	}
	href := attendeeChanges.added[0]
	valid := strictPrivateCommentClearingVerifyCancel(t, label+" attendee CANCEL", afterAttendeeInbox[href], organizerObject, organizer)
	valid = strictPrivateCommentClearingVerifyRemoved(t, label+" organizer stored", organizerObject.body, afterOrganizer, organizerObject, organizer, attendee) && valid
	if !valid {
		return fmt.Errorf("%s attendee removal validation failed", label)
	}
	organizerObject.body = afterOrganizer
	return nil
}

func strictPrivateCommentClearingCleanup(ctx context.Context, t *harness.T, fixture *strictPrivateCommentClearingFixture, label string) error {
	var first error
	record := func(err error) {
		if err != nil && first == nil {
			first = err
		}
	}
	record(strictPrivateCommentOrganizerCleanup(ctx, t, fixture.organizer, label+" organizer and attendee fixtures"))
	current, err := strictPrivateCommentsSnapshotLabel(ctx, t.Client, fixture.attendeeInbox, "attendee Inbox")
	record(err)
	if err == nil {
		paths := make([]string, 0, len(current))
		for href := range current {
			paths = append(paths, href)
		}
		sort.Strings(paths)
		for _, href := range paths {
			if _, baseline := fixture.attendeeInboxBaseline[href]; baseline {
				continue
			}
			if !fixture.attendeeTrackedInbox[href] && !strictPrivateCommentsContainsUID(current[href], fixture.organizer.comments.uids, fixture.organizer.comments.namespace) {
				continue
			}
			record(strictSharingDeleteVerified(ctx, t.Client, href, label+" attendee message "+href))
		}
	}
	after, err := strictPrivateCommentsSnapshotLabel(ctx, t.Client, fixture.attendeeInbox, "attendee Inbox")
	record(err)
	if err == nil && !reflect.DeepEqual(after, fixture.attendeeInboxBaseline) {
		t.Notef("%s attendee Inbox differs from its original baseline after cleanup", label)
		record(fmt.Errorf("%s attendee Inbox baseline differs", label))
	}
	return first
}

func strictPrivateCommentClearingRun(ctx context.Context, t *harness.T) error {
	if t.Client2 == nil {
		return fmt.Errorf("19k.3 second user is unavailable: %w", fixtures.ErrUnsupported)
	}
	organizer, err := user2Mailto(ctx, t)
	if err != nil {
		return err
	}
	inbox, err := strictAgentUser2Inbox(ctx, t)
	if err != nil {
		return err
	}
	home, err := user2CalendarHome(ctx, t)
	if err != nil {
		return err
	}
	if organizer == "" || inbox == "" || home == "" || t.Feats.ScheduleInboxURL == "" {
		return fmt.Errorf("19k.3 organizer discovery or attendee Inbox is unavailable: %w", fixtures.ErrUnsupported)
	}
	inbox, err = strictSharingResolvePath(t.Client2, "/", inbox)
	if err != nil {
		return err
	}
	home, err = strictSharingResolvePath(t.Client2, "/", home)
	if err != nil {
		return err
	}
	attendeeHome, err := strictSharingResolvePath(t.Client, "/", t.Feats.CalendarHome)
	if err != nil {
		return err
	}
	attendeeInbox, err := strictSharingResolvePath(t.Client, "/", t.Feats.ScheduleInboxURL)
	if err != nil {
		return err
	}
	initialOrganizerInbox, err := strictPrivateCommentsSnapshot(ctx, t.Client2, inbox)
	if err != nil {
		return strictPrivateCommentClearingSetupError(t, err)
	}
	initialAttendeeInbox, err := strictPrivateCommentsSnapshotLabel(ctx, t.Client, attendeeInbox, "attendee Inbox")
	if err != nil {
		return strictPrivateCommentClearingSetupError(t, err)
	}
	attendeeBaseline, err := strictPrivateCommentOrganizerHomeSnapshot(ctx, t.Client, attendeeHome)
	if err != nil {
		return strictPrivateCommentClearingSetupError(t, err)
	}
	organizerBaseline, err := strictPrivateCommentOrganizerHomeSnapshot(ctx, t.Client2, home)
	if err != nil {
		return strictPrivateCommentClearingSetupError(t, err)
	}
	comments := &strictPrivateCommentsFixture{batch: "19k.3", organizer: organizer, attendee: t.Feats.CalendarUserAddresses[0], namespace: t.Fixtures.Namespace, inbox: inbox, initialInbox: initialOrganizerInbox, trackedInbox: map[string]bool{}, uids: map[string]bool{}}
	organizerFixture := &strictPrivateCommentOrganizerFixture{batch: "19k.3", comments: comments, attendeeHome: attendeeHome, organizerHome: home, attendeeHomeBaseline: attendeeBaseline, organizerHomeBaseline: organizerBaseline}
	fixture := &strictPrivateCommentClearingFixture{organizer: organizerFixture, attendeeInbox: attendeeInbox, attendeeInboxBaseline: initialAttendeeInbox, attendeeTrackedInbox: map[string]bool{}}
	defer func() {
		if fixture.cleaned {
			return
		}
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := strictPrivateCommentClearingCleanup(cleanupCtx, t, fixture, "19k.3 deferred cleanup"); err != nil {
			t.Notef("19k.3 deferred cleanup: %v", err)
		}
	}()
	ran := 0
	for _, component := range []string{"VEVENT", "VTODO"} {
		organizerCalendar, err := strictPrivateCommentOrganizerCreateCalendar(ctx, t, organizerFixture, t.Client2, home, component, false)
		if err != nil {
			if errors.Is(err, fixtures.ErrUnsupported) {
				t.Notef("19k.3 %s organizer calendar unavailable: %v", component, err)
				continue
			}
			return err
		}
		attendeeCalendar, err := strictPrivateCommentOrganizerCreateCalendar(ctx, t, organizerFixture, t.Client, attendeeHome, component, true)
		if err != nil {
			if errors.Is(err, fixtures.ErrUnsupported) {
				t.Notef("19k.3 %s attendee calendar unavailable: %v", component, err)
				continue
			}
			return err
		}
		organizerComponents, organizerPresent, err := strictPrivateCommentOrganizerComponentsBatch(ctx, t, t.Client2, organizerCalendar, "19k.3")
		if err != nil {
			return strictPrivateCommentsSetupError(err)
		}
		attendeeComponents, attendeePresent, err := strictPrivateCommentsCalendarComponentsBatch(ctx, t, attendeeCalendar, "19k.3")
		if err != nil {
			return strictPrivateCommentsSetupError(err)
		}
		if organizerPresent && !organizerComponents[component] || attendeePresent && !attendeeComponents[component] {
			t.Notef("19k.3 %s variants skipped: component is not advertised on both calendars", component)
			continue
		}
		uid := t.Fixtures.Path("strict-private-comments-clearing-"+strings.ToLower(component)) + "@caldavtest.local"
		organizerObject, err := strictPrivateCommentOrganizerBaseline(ctx, t, organizerFixture, organizerCalendar, component, uid, organizer, comments.attendee)
		if err != nil {
			if errors.Is(err, fixtures.ErrUnsupported) {
				t.Notef("19k.3 %s organizer baseline unavailable: %v", component, err)
				continue
			}
			return err
		}
		attendeeObject, err := strictPrivateCommentsBaselineWithUID(ctx, t, comments, attendeeCalendar, component, uid)
		if err != nil {
			if errors.Is(err, fixtures.ErrUnsupported) {
				t.Notef("19k.3 %s attendee baseline unavailable: %v", component, err)
				continue
			}
			return err
		}
		comment := strictPrivateCommentValue{value: "Initial private comment for " + component, fixture: "comment-" + strings.ToLower(component)}
		if err := strictPrivateCommentClearingCreate(ctx, t, fixture, attendeeObject, organizerObject, organizer, comment); err != nil {
			return err
		}
		if err := strictPrivateCommentClearingClear(ctx, t, fixture, attendeeObject, organizerObject, organizer); err != nil {
			return err
		}
		if err := strictPrivateCommentClearingRemove(ctx, t, fixture, organizerObject, organizer); err != nil {
			return err
		}
		ran++
	}
	if ran == 0 {
		return fmt.Errorf("19k.3 no VEVENT or VTODO clearing profile is supported: %w", fixtures.ErrUnsupported)
	}
	if err := strictPrivateCommentClearingCleanup(ctx, t, fixture, "19k.3 explicit cleanup"); err != nil {
		return err
	}
	fixture.cleaned = true
	organizerFixture.cleaned = true
	t.Notef("19k.3 completed comment clearing, attendee removal, and CANCEL sanitization for %d component profiles with baseline-preserving cleanup", ran)
	return nil
}
