package groups

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

type strictPrivateCommentOutputComponent struct {
	name         string
	recurrenceID string
	instance     int
	attendees    []string
	dtstamps     []string
	comments     []strictPrivateCommentOrganizerProperty
}

type strictPrivateCommentOutputFixture struct {
	clearing          *strictPrivateCommentClearingFixture
	organizerMessages map[string]string
	attendeeMessages  map[string]string
}

func strictPrivateCommentOutputProperty(line string) strictPrivateCommentOrganizerProperty {
	_, value, nameAndParameters := strictAllowedChangeLineProperty(line)
	property := strictPrivateCommentOrganizerProperty{value: value}
	for _, candidate := range nameAndParameters[1:] {
		name, value, ok := strings.Cut(candidate, "=")
		if !ok {
			continue
		}
		value = strings.TrimSpace(value)
		quoted := len(value) >= 2 && strings.HasPrefix(value, `"`) && strings.HasSuffix(value, `"`)
		if quoted {
			value = value[1 : len(value)-1]
		}
		property.parameters = append(property.parameters, strictPrivateCommentOrganizerParameter{name: strings.ToUpper(strings.TrimSpace(name)), value: value, quoted: quoted})
	}
	return property
}

func strictPrivateCommentOutputComponents(body []byte) []strictPrivateCommentOutputComponent {
	lines := ical.Unfold(string(body))
	instances := map[string]int{}
	components := []strictPrivateCommentOutputComponent{}
	for _, frame := range strictAllowedChangeFrames(lines) {
		if frame.name != "VEVENT" && frame.name != "VTODO" && frame.name != "VJOURNAL" {
			continue
		}
		key := frame.name + "\x00" + frame.recurrenceID
		instances[key]++
		component := strictPrivateCommentOutputComponent{name: frame.name, recurrenceID: frame.recurrenceID, instance: instances[key]}
		depth := 0
		for index := frame.start + 1; index < frame.end; index++ {
			trimmed := strings.TrimSpace(lines[index])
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
			name, value, _ := strictAllowedChangeLineProperty(lines[index])
			switch name {
			case "ATTENDEE":
				component.attendees = append(component.attendees, strings.TrimSpace(value))
			case "DTSTAMP":
				component.dtstamps = append(component.dtstamps, strings.TrimSpace(value))
			case strictPrivateAttendeeCommentProperty:
				component.comments = append(component.comments, strictPrivateCommentOutputProperty(lines[index]))
			}
		}
		components = append(components, component)
	}
	return components
}

func strictPrivateCommentOutputComponentLabel(component strictPrivateCommentOutputComponent) string {
	label := component.name
	if component.recurrenceID != "" {
		label += " recurrence " + component.recurrenceID
	}
	if component.instance > 1 {
		label += " instance " + strconv.Itoa(component.instance)
	}
	return label
}

func strictPrivateCommentOutputValidate(t *harness.T, label string, body []byte) bool {
	if _, err := strictPrivateEventsCanonical(body); err != nil {
		t.Errorf("%s output is invalid hierarchical iCalendar: %v", label, err)
		return false
	}
	valid := true
	for _, component := range strictPrivateCommentOutputComponents(body) {
		componentLabel := strictPrivateCommentOutputComponentLabel(component)
		for _, stamp := range component.dtstamps {
			if _, ok := strictSchedulingMatrixUTC(t, label+" "+componentLabel+" DTSTAMP", stamp); !ok {
				valid = false
			}
		}
		seen := map[string]bool{}
		for index, comment := range component.comments {
			propertyLabel := fmt.Sprintf("%s %s ATTENDEE-COMMENT %d", label, componentLabel, index+1)
			stamps := strictPrivateCommentOrganizerParameters(comment, strictPrivateAttendeeCommentDTSTAMP)
			if len(stamps) != 1 {
				t.Errorf("%s DTSTAMP parameter count = %d, want one", propertyLabel, len(stamps))
				valid = false
			} else {
				if stamps[0].quoted {
					t.Errorf("%s DTSTAMP parameter is quoted, want date-time syntax", propertyLabel)
					valid = false
				}
				if _, ok := strictSchedulingMatrixUTC(t, propertyLabel+" DTSTAMP parameter", stamps[0].value); !ok {
					valid = false
				}
			}
			refs := strictPrivateCommentOrganizerParameters(comment, strictPrivateAttendeeCommentRef)
			if len(refs) != 1 {
				t.Errorf("%s ATTENDEE-REF parameter count = %d, want one", propertyLabel, len(refs))
				valid = false
				continue
			}
			if !refs[0].quoted {
				t.Errorf("%s ATTENDEE-REF parameter is not DQUOTE enclosed", propertyLabel)
				valid = false
				continue
			}
			if strings.TrimSpace(refs[0].value) == "" {
				t.Errorf("%s ATTENDEE-REF parameter is empty", propertyLabel)
				valid = false
				continue
			}
			matched := false
			for _, attendee := range component.attendees {
				if refs[0].value == attendee {
					matched = true
					break
				}
			}
			if !matched {
				t.Errorf("%s ATTENDEE-REF = %q, want a value matching one component ATTENDEE %q", propertyLabel, refs[0].value, component.attendees)
				valid = false
			}
			if seen[refs[0].value] {
				t.Errorf("%s duplicate ATTENDEE-COMMENT for reference %q in %s", propertyLabel, refs[0].value, componentLabel)
				valid = false
			}
			seen[refs[0].value] = true
		}
	}
	return valid
}

func strictPrivateCommentOutputIdentity(t *harness.T, label string, body []byte, object *strictPrivateCommentsObject, organizer, attendee string, message bool) bool {
	valid := strictSchedulingMatrixComponentShape(t, label, body, object.component, message)
	if values := strictPrivateCommentsComponentProperties(body, object.component, "UID"); len(values) != 1 || values[0].Value != object.uid {
		t.Errorf("%s UID values = %+v, want %s", label, values, object.uid)
		valid = false
	}
	if values := strictPrivateCommentsComponentProperties(body, object.component, "ORGANIZER"); len(values) != 1 || !strings.EqualFold(values[0].Value, organizer) {
		t.Errorf("%s ORGANIZER values = %+v, want %s", label, values, organizer)
		valid = false
	}
	matches := 0
	for _, property := range strictPrivateCommentsComponentProperties(body, object.component, "ATTENDEE") {
		if strings.EqualFold(property.Value, attendee) {
			matches++
		}
	}
	if matches != 1 {
		t.Errorf("%s matching ATTENDEE count = %d, want one for %s", label, matches, attendee)
		valid = false
	}
	return valid
}

func strictPrivateCommentOutputStored(t *harness.T, label string, body []byte, object *strictPrivateCommentsObject, organizer, attendee, wantValue string) bool {
	if !strictPrivateCommentOutputValidate(t, label, body) {
		return false
	}
	valid := strictPrivateCommentOutputIdentity(t, label, body, object, organizer, attendee, false)
	properties := strictPrivateCommentOrganizerProperties(body, object.component, strictPrivateAttendeeCommentProperty)
	if len(properties) != 1 {
		t.Errorf("%s stored ATTENDEE-COMMENT count = %d, want one for the single-respondent profile", label, len(properties))
		valid = false
	} else if properties[0].value != wantValue {
		t.Errorf("%s stored ATTENDEE-COMMENT value = %q, want %q", label, properties[0].value, wantValue)
		valid = false
	}
	return valid
}

func strictPrivateCommentOutputMessage(t *harness.T, label string, body []byte, object *strictPrivateCommentsObject, organizer, attendee, method string, attendeeBound bool) bool {
	valid := strictPrivateCommentOutputIdentity(t, label, body, object, organizer, attendee, true)
	if methods := strictSchedulingMatrixTopLevelProperties(body, "METHOD"); len(methods) != 1 || !strings.EqualFold(methods[0].Value, method) {
		t.Errorf("%s METHOD values = %+v, want one %s", label, methods, method)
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
	stamps := strictPrivateCommentsComponentProperties(body, object.component, "DTSTAMP")
	if len(stamps) != 1 {
		t.Errorf("%s component DTSTAMP count = %d, want one", label, len(stamps))
		valid = false
	} else if _, ok := strictSchedulingMatrixUTC(t, label+" component DTSTAMP", stamps[0].Value); !ok {
		valid = false
	}
	valid = strictPrivateCommentOutputValidate(t, label, body) && valid
	properties := strictICalProperties(body, strictPrivateAttendeeCommentProperty)
	if attendeeBound {
		if len(properties) != 0 {
			t.Errorf("%s attendee-bound %s contains %d ATTENDEE-COMMENT properties, want none", label, method, len(properties))
			valid = false
		}
	} else if len(properties) != 0 {
		t.Notef("%s organizer-bound %s contains %d ATTENDEE-COMMENT properties; each is validated without imposing the attendee-bound prohibition", label, method, len(properties))
	}
	return valid
}

func strictPrivateCommentOutputSetupError(t *harness.T, err error) error {
	var unavailable *strictPrivateEventsPublicUnavailable
	if errors.As(err, &unavailable) {
		return strictPrivateCommentsSetupError(err)
	}
	t.Errorf("19k.5 initial scheduling state snapshot: %v", err)
	return err
}

func strictPrivateCommentOutputMutate(ctx context.Context, t *harness.T, fixture *strictPrivateCommentOutputFixture, attendeeObject, organizerObject *strictPrivateCommentsObject, organizer string, comment strictPrivateCommentValue, update bool) error {
	clearing := fixture.clearing
	comments := clearing.organizer.comments
	component := attendeeObject.component
	attendee := comments.attendee
	operation := "add"
	if update {
		operation = "update"
	}
	label := "19k.5 " + component + " comment " + operation
	updated, err := strictPrivateCommentOrganizerUpdatedBody(attendeeObject, comment, update)
	if err != nil {
		return err
	}
	beforeOrganizer, err := strictPrivateCommentOrganizerGet(ctx, t, t.Client2, organizerObject.absolute, label+" organizer before")
	if err != nil {
		return err
	}
	wantBefore := 0
	if update {
		wantBefore = 1
	}
	if properties := strictPrivateCommentOrganizerProperties(beforeOrganizer, component, strictPrivateAttendeeCommentProperty); len(properties) != wantBefore {
		t.Errorf("%s organizer before ATTENDEE-COMMENT count = %d, want %d", label, len(properties), wantBefore)
		return fmt.Errorf("%s organizer before state differs", label)
	}
	beforeOrganizerInbox, err := strictPrivateCommentsOperationalSnapshot(ctx, t, comments, label+" organizer Inbox before")
	if err != nil {
		return err
	}
	beforeAttendeeInbox, err := strictPrivateCommentClearingSnapshot(ctx, t, t.Client, clearing.attendeeInbox, label+" attendee Inbox before")
	if err != nil {
		return err
	}
	response, err := t.Fixtures.RequestNoRedirect(ctx, http.MethodPut, attendeeObject.path, updated, map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
	if err != nil {
		return err
	}
	strictNoteStatus(t, label+" attendee PUT", response)
	if response.Status != http.StatusOK && response.Status != http.StatusNoContent {
		t.Errorf("%s attendee PUT returned HTTP %d, want 200 or 204", label, response.Status)
		return fmt.Errorf("%s attendee PUT status differs", label)
	}
	stored, err := strictPrivateCommentsReadStored(ctx, t, attendeeObject, updated, organizer, attendee, &comment, label+" attendee stored")
	if err != nil {
		return err
	}
	afterOrganizerInbox, err := strictPrivateCommentsOperationalSnapshot(ctx, t, comments, label+" organizer Inbox after")
	if err != nil {
		return err
	}
	afterAttendeeInbox, err := strictPrivateCommentClearingSnapshot(ctx, t, t.Client, clearing.attendeeInbox, label+" attendee Inbox after")
	if err != nil {
		return err
	}
	afterOrganizer, err := strictPrivateCommentOrganizerGet(ctx, t, t.Client2, organizerObject.absolute, label+" organizer after")
	if err != nil {
		return err
	}
	organizerChanges := strictPrivateCommentsDiff(t, comments, beforeOrganizerInbox, afterOrganizerInbox, label)
	if len(organizerChanges.added) != 1 {
		t.Errorf("%s produced %d new organizer messages, want one REPLY", label, len(organizerChanges.added))
		return fmt.Errorf("%s REPLY count differs", label)
	}
	attendeeChanges := strictPrivateCommentClearingDiff(t, clearing, beforeAttendeeInbox, afterAttendeeInbox, label)
	if len(attendeeChanges.added) != 0 || len(attendeeChanges.changed) != 0 || len(attendeeChanges.removed) != 0 {
		t.Errorf("%s attendee Inbox changed during comment processing", label)
		return fmt.Errorf("%s attendee Inbox changed", label)
	}
	href := organizerChanges.added[0]
	fixture.organizerMessages[href] = attendeeObject.uid
	if !strictPrivateCommentsVerifyReply(t, label+" REPLY", afterOrganizerInbox[href], attendeeObject, organizer, attendee, &comment) {
		return fmt.Errorf("%s REPLY validation failed", label)
	}
	if !strictPrivateCommentOutputMessage(t, label+" REPLY output", afterOrganizerInbox[href], attendeeObject, organizer, attendee, "REPLY", false) {
		return fmt.Errorf("%s generated REPLY output validation failed", label)
	}
	if !strictPrivateCommentOutputStored(t, label+" organizer stored output", afterOrganizer, organizerObject, organizer, attendee, comment.value) {
		return fmt.Errorf("%s retrieved organizer output validation failed", label)
	}
	attendeeObject.body = stored
	organizerObject.body = afterOrganizer
	t.Notef("%s validated retrieved organizer data and generated REPLY output with successful client PUT HTTP %d", label, response.Status)
	return nil
}

func strictPrivateCommentOutputOrganizerUpdate(ctx context.Context, t *harness.T, fixture *strictPrivateCommentOutputFixture, organizerObject *strictPrivateCommentsObject, organizer string) error {
	clearing := fixture.clearing
	comments := clearing.organizer.comments
	component := organizerObject.component
	attendee := comments.attendee
	label := "19k.5 " + component + " organizer output update"
	updated, err := strictAllowedChangeEditProperty(organizerObject.body, strictAllowedChangeTarget{component: component}, "SUMMARY", "modify", "Organizer output validation update")
	if err != nil {
		return err
	}
	beforeComments := strictPrivateCommentOrganizerProperties(organizerObject.body, component, strictPrivateAttendeeCommentProperty)
	afterComments := strictPrivateCommentOrganizerProperties(updated, component, strictPrivateAttendeeCommentProperty)
	if !reflect.DeepEqual(beforeComments, afterComments) {
		return fmt.Errorf("%s client fixture changed ATTENDEE-COMMENT data", label)
	}
	beforeOrganizerInbox, err := strictPrivateCommentsOperationalSnapshot(ctx, t, comments, label+" organizer Inbox before")
	if err != nil {
		return err
	}
	beforeAttendeeInbox, err := strictPrivateCommentClearingSnapshot(ctx, t, t.Client, clearing.attendeeInbox, label+" attendee Inbox before")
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
	afterOrganizerInbox, err := strictPrivateCommentsOperationalSnapshot(ctx, t, comments, label+" organizer Inbox after")
	if err != nil {
		return err
	}
	afterAttendeeInbox, err := strictPrivateCommentClearingSnapshot(ctx, t, t.Client, clearing.attendeeInbox, label+" attendee Inbox after")
	if err != nil {
		return err
	}
	organizerChanges := strictPrivateCommentsDiff(t, comments, beforeOrganizerInbox, afterOrganizerInbox, label)
	if len(organizerChanges.added) != 0 || len(organizerChanges.changed) != 0 || len(organizerChanges.removed) != 0 {
		t.Errorf("%s organizer Inbox changed during organizer-triggered update", label)
		return fmt.Errorf("%s organizer Inbox changed", label)
	}
	attendeeChanges := strictPrivateCommentClearingDiff(t, clearing, beforeAttendeeInbox, afterAttendeeInbox, label)
	if len(attendeeChanges.added) != 1 {
		t.Errorf("%s produced %d new attendee messages, want one REQUEST", label, len(attendeeChanges.added))
		return fmt.Errorf("%s REQUEST count differs", label)
	}
	href := attendeeChanges.added[0]
	fixture.attendeeMessages[href] = organizerObject.uid
	if !strictPrivateCommentOutputMessage(t, label+" attendee REQUEST output", afterAttendeeInbox[href], organizerObject, organizer, attendee, "REQUEST", true) {
		return fmt.Errorf("%s generated attendee REQUEST output validation failed", label)
	}
	if !strictPrivateCommentOutputValidate(t, label+" organizer stored output", afterOrganizer) {
		return fmt.Errorf("%s retrieved organizer output validation failed", label)
	}
	storedComments := strictPrivateCommentOrganizerProperties(afterOrganizer, component, strictPrivateAttendeeCommentProperty)
	if !reflect.DeepEqual(beforeComments, storedComments) {
		t.Errorf("%s organizer-triggered update changed server-owned ATTENDEE-COMMENT data", label)
		return fmt.Errorf("%s stored comment changed", label)
	}
	organizerObject.body = afterOrganizer
	t.Notef("%s validated sanitized attendee REQUEST and preserved organizer output with successful client PUT HTTP %d", label, response.Status)
	return nil
}

func strictPrivateCommentOutputFinal(ctx context.Context, t *harness.T, fixture *strictPrivateCommentOutputFixture, organizerObject *strictPrivateCommentsObject, organizer, wantValue string) error {
	clearing := fixture.clearing
	comments := clearing.organizer.comments
	component := organizerObject.component
	attendee := comments.attendee
	label := "19k.5 " + component + " final output"
	stored, err := strictPrivateCommentOrganizerGet(ctx, t, t.Client2, organizerObject.absolute, label+" organizer GET")
	if err != nil {
		return err
	}
	if !strictPrivateCommentOutputStored(t, label+" retrieved organizer data", stored, organizerObject, organizer, attendee, wantValue) {
		return fmt.Errorf("%s final organizer validation failed", label)
	}
	organizerInbox, err := strictPrivateCommentsOperationalSnapshot(ctx, t, comments, label+" organizer Inbox")
	if err != nil {
		return err
	}
	attendeeInbox, err := strictPrivateCommentClearingSnapshot(ctx, t, t.Client, clearing.attendeeInbox, label+" attendee Inbox")
	if err != nil {
		return err
	}
	organizerHrefs := []string{}
	for href, uid := range fixture.organizerMessages {
		if uid == organizerObject.uid {
			organizerHrefs = append(organizerHrefs, href)
		}
	}
	sort.Strings(organizerHrefs)
	for _, href := range organizerHrefs {
		body, ok := organizerInbox[href]
		if !ok {
			t.Errorf("%s tracked organizer message %s is missing", label, href)
			return fmt.Errorf("%s organizer message missing", label)
		}
		if !strictPrivateCommentOutputMessage(t, label+" generated organizer message "+href, body, organizerObject, organizer, attendee, "REPLY", false) {
			return fmt.Errorf("%s final generated organizer message validation failed", label)
		}
	}
	attendeeHrefs := []string{}
	for href, uid := range fixture.attendeeMessages {
		if uid == organizerObject.uid {
			attendeeHrefs = append(attendeeHrefs, href)
		}
	}
	sort.Strings(attendeeHrefs)
	for _, href := range attendeeHrefs {
		body, ok := attendeeInbox[href]
		if !ok {
			t.Errorf("%s tracked attendee message %s is missing", label, href)
			return fmt.Errorf("%s attendee message missing", label)
		}
		if !strictPrivateCommentOutputMessage(t, label+" generated attendee message "+href, body, organizerObject, organizer, attendee, "REQUEST", true) {
			return fmt.Errorf("%s final generated attendee message validation failed", label)
		}
	}
	t.Notef("%s revalidated retrieved organizer data and %d organizer plus %d attendee generated messages", label, len(organizerHrefs), len(attendeeHrefs))
	return nil
}

func strictPrivateCommentOutputRun(ctx context.Context, t *harness.T) error {
	if t.Client2 == nil {
		return fmt.Errorf("19k.5 second user is unavailable: %w", fixtures.ErrUnsupported)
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
		return fmt.Errorf("19k.5 organizer discovery or attendee Inbox is unavailable: %w", fixtures.ErrUnsupported)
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
		return strictPrivateCommentOutputSetupError(t, err)
	}
	initialAttendeeInbox, err := strictPrivateCommentsSnapshotLabel(ctx, t.Client, attendeeInbox, "attendee Inbox")
	if err != nil {
		return strictPrivateCommentOutputSetupError(t, err)
	}
	attendeeBaseline, err := strictPrivateCommentOrganizerHomeSnapshot(ctx, t.Client, attendeeHome)
	if err != nil {
		return strictPrivateCommentOutputSetupError(t, err)
	}
	organizerBaseline, err := strictPrivateCommentOrganizerHomeSnapshot(ctx, t.Client2, home)
	if err != nil {
		return strictPrivateCommentOutputSetupError(t, err)
	}
	comments := &strictPrivateCommentsFixture{batch: "19k.5", organizer: organizer, attendee: t.Feats.CalendarUserAddresses[0], namespace: t.Fixtures.Namespace, inbox: inbox, initialInbox: initialOrganizerInbox, trackedInbox: map[string]bool{}, uids: map[string]bool{}}
	organizerFixture := &strictPrivateCommentOrganizerFixture{batch: "19k.5", comments: comments, attendeeHome: attendeeHome, organizerHome: home, attendeeHomeBaseline: attendeeBaseline, organizerHomeBaseline: organizerBaseline}
	clearing := &strictPrivateCommentClearingFixture{organizer: organizerFixture, attendeeInbox: attendeeInbox, attendeeInboxBaseline: initialAttendeeInbox, attendeeTrackedInbox: map[string]bool{}}
	fixture := &strictPrivateCommentOutputFixture{clearing: clearing, organizerMessages: map[string]string{}, attendeeMessages: map[string]string{}}
	defer func() {
		if clearing.cleaned {
			return
		}
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := strictPrivateCommentClearingCleanup(cleanupCtx, t, clearing, "19k.5 deferred cleanup"); err != nil {
			t.Notef("19k.5 deferred cleanup: %v", err)
		}
	}()
	ran := 0
	for _, component := range []string{"VEVENT", "VTODO"} {
		organizerCalendar, err := strictPrivateCommentOrganizerCreateCalendar(ctx, t, organizerFixture, t.Client2, home, component, false)
		if err != nil {
			if errors.Is(err, fixtures.ErrUnsupported) {
				t.Notef("19k.5 %s organizer calendar unavailable: %v", component, err)
				continue
			}
			return err
		}
		attendeeCalendar, err := strictPrivateCommentOrganizerCreateCalendar(ctx, t, organizerFixture, t.Client, attendeeHome, component, true)
		if err != nil {
			if errors.Is(err, fixtures.ErrUnsupported) {
				t.Notef("19k.5 %s attendee calendar unavailable: %v", component, err)
				continue
			}
			return err
		}
		organizerComponents, organizerPresent, err := strictPrivateCommentOrganizerComponentsBatch(ctx, t, t.Client2, organizerCalendar, "19k.5")
		if err != nil {
			return strictPrivateCommentsSetupError(err)
		}
		attendeeComponents, attendeePresent, err := strictPrivateCommentsCalendarComponentsBatch(ctx, t, attendeeCalendar, "19k.5")
		if err != nil {
			return strictPrivateCommentsSetupError(err)
		}
		if organizerPresent && !organizerComponents[component] || attendeePresent && !attendeeComponents[component] {
			t.Notef("19k.5 %s variants skipped: component is not advertised on both calendars", component)
			continue
		}
		uid := t.Fixtures.Path("strict-private-comments-output-"+strings.ToLower(component)) + "@caldavtest.local"
		organizerObject, err := strictPrivateCommentOrganizerBaseline(ctx, t, organizerFixture, organizerCalendar, component, uid, organizer, comments.attendee)
		if err != nil {
			if errors.Is(err, fixtures.ErrUnsupported) {
				t.Notef("19k.5 %s organizer baseline unavailable: %v", component, err)
				continue
			}
			return err
		}
		trackedBefore := map[string]bool{}
		for href := range comments.trackedInbox {
			trackedBefore[href] = true
		}
		attendeeObject, err := strictPrivateCommentsBaselineWithUID(ctx, t, comments, attendeeCalendar, component, uid)
		if err != nil {
			if errors.Is(err, fixtures.ErrUnsupported) {
				t.Notef("19k.5 %s attendee baseline unavailable: %v", component, err)
				continue
			}
			return err
		}
		for href := range comments.trackedInbox {
			if !trackedBefore[href] {
				fixture.organizerMessages[href] = uid
			}
		}
		initial := strictPrivateCommentValue{value: "Initial output comment for " + component, fixture: "comment-" + strings.ToLower(component)}
		if err := strictPrivateCommentOutputMutate(ctx, t, fixture, attendeeObject, organizerObject, organizer, initial, false); err != nil {
			return err
		}
		updated := strictPrivateCommentValue{value: "Updated output comment for " + component, fixture: "comment-" + strings.ToLower(component)}
		if err := strictPrivateCommentOutputMutate(ctx, t, fixture, attendeeObject, organizerObject, organizer, updated, true); err != nil {
			return err
		}
		if err := strictPrivateCommentOutputOrganizerUpdate(ctx, t, fixture, organizerObject, organizer); err != nil {
			return err
		}
		if err := strictPrivateCommentOutputFinal(ctx, t, fixture, organizerObject, organizer, updated.value); err != nil {
			return err
		}
		ran++
	}
	if ran == 0 {
		return fmt.Errorf("19k.5 no VEVENT or VTODO server-output profile is supported: %w", fixtures.ErrUnsupported)
	}
	if err := strictPrivateCommentClearingCleanup(ctx, t, clearing, "19k.5 explicit cleanup"); err != nil {
		return err
	}
	clearing.cleaned = true
	organizerFixture.cleaned = true
	t.Notef("19k.5 completed server-output validation for %d component profiles with baseline-preserving cleanup", ran)
	return nil
}
