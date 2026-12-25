package groups

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

type strictPrivateCommentForgeryTarget struct {
	name              string
	path              string
	body              []byte
	organizerTarget   bool
	create            bool
	exactPrecondition bool
}

func strictPrivateCommentForgeryComponents() []string {
	return []string{"VEVENT", "VTODO", "VJOURNAL"}
}

func strictPrivateCommentForgeryServerComponent(component string) bool {
	return component == "VEVENT" || component == "VTODO"
}

func strictPrivateCommentForgerySetupError(t *harness.T, err error) error {
	var unavailable *strictPrivateEventsPublicUnavailable
	if errors.As(err, &unavailable) {
		return strictPrivateCommentsSetupError(err)
	}
	t.Errorf("19k.4 initial scheduling state snapshot: %v", err)
	return err
}

func strictPrivateCommentForgeryDuplicateBody(body []byte, component, property, uid, attendee string, existing bool) ([]byte, error) {
	if property != strictPrivateCommentProperty && property != strictPrivateAttendeeCommentProperty {
		return nil, fmt.Errorf("unknown duplicate comment property %s", property)
	}
	updated := append([]byte(nil), body...)
	var err error
	if uid != "" {
		updated, err = strictAllowedChangeEditProperty(updated, strictAllowedChangeTarget{component: component}, "UID", "modify", uid)
		if err != nil {
			return nil, err
		}
	}
	count := 2
	if existing {
		count = 1
	}
	for index := 0; index < count; index++ {
		line := ""
		if property == strictPrivateCommentProperty {
			line = strictPrivateCommentLine(strictPrivateCommentValue{value: fmt.Sprintf("Forged duplicate private comment %d", index+1), fixture: fmt.Sprintf("duplicate-private-%d", index+1)})
		} else {
			line = strictPrivateAttendeeCommentProperty + ";" + strictPrivateAttendeeCommentDTSTAMP + fmt.Sprintf("=20260102T03040%dZ", index) + ";" + strictPrivateAttendeeCommentRef + "=\"" + attendee + "\";X-FIXTURE=duplicate-" + fmt.Sprintf("%d", index+1) + ":Forged duplicate attendee comment " + fmt.Sprintf("%d", index+1)
		}
		updated, err = strictAgentInsertPropertyLine(updated, strictAllowedChangeTarget{component: component}, line)
		if err != nil {
			return nil, err
		}
	}
	return updated, nil
}

func strictPrivateCommentForgeryChangeBody(body []byte, component, change, attendee string) ([]byte, error) {
	properties := strictPrivateCommentOrganizerProperties(body, component, strictPrivateAttendeeCommentProperty)
	if len(properties) != 1 {
		return nil, fmt.Errorf("change fixture attendee comment count = %d, want one", len(properties))
	}
	property := properties[0]
	refs := strictPrivateCommentOrganizerParameters(property, strictPrivateAttendeeCommentRef)
	if len(refs) != 1 || refs[0].value != attendee {
		return nil, fmt.Errorf("change fixture attendee references = %+v, want %s", refs, attendee)
	}
	switch change {
	case "value":
		return strictAllowedChangeEditProperty(body, strictAllowedChangeTarget{component: component}, strictPrivateAttendeeCommentProperty, "modify", "Client-forged changed value")
	case "dtstamp":
		stamps := strictPrivateCommentOrganizerParameters(property, strictPrivateAttendeeCommentDTSTAMP)
		if len(stamps) != 1 {
			return nil, fmt.Errorf("change fixture DTSTAMP parameters = %+v, want one", stamps)
		}
		return strictForceSendSetParameter(body, strictPrivateAttendeeCommentProperty, property.value, strictPrivateAttendeeCommentDTSTAMP, "20000101T000000Z")
	case "ref":
		return strictForceSendSetParameter(body, strictPrivateAttendeeCommentProperty, property.value, strictPrivateAttendeeCommentRef, `"mailto:mallory@example.test"`)
	default:
		return nil, fmt.Errorf("unknown attendee comment change %s", change)
	}
}

func strictPrivateCommentForgeryDirectErrors(root *strictXMLNode) []string {
	direct := []string{}
	if root == nil {
		return direct
	}
	for _, child := range root.Children {
		if child.Name.Space != calendarserverNS && child.Name.Space != caldavNamespace {
			continue
		}
		direct = append(direct, "{"+child.Name.Space+"}"+child.Name.Local)
	}
	sort.Strings(direct)
	return direct
}

func strictPrivateCommentForgeryResponse(t *harness.T, label string, response *client.Response, exact bool) bool {
	if !strictNon2xx(t, label, response) {
		return false
	}
	if exact {
		return strictExpectPrecondition(t, label, response.Body, calendarserverNS, "valid-attendee-comment-change") != nil
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		t.Errorf("%s: malformed error XML: %v", label, err)
		return false
	}
	if root == nil || root.Name.Space != davNamespace || root.Name.Local != "error" {
		t.Errorf("%s: error response root is not DAV:error", label)
		return false
	}
	direct := strictPrivateCommentForgeryDirectErrors(root)
	if len(direct) == 0 {
		t.Errorf("%s: DAV:error missing a direct CS or CALDAV precondition", label)
		return false
	}
	t.Notef("%s recorded HTTP %d with direct duplicate error(s) %s; the frozen draft assigns no duplicate-specific element", label, response.Status, strings.Join(direct, ","))
	return true
}

func strictPrivateCommentForgerySame(t *harness.T, label string, before, after []byte) bool {
	want, err := strictPrivateEventsCanonical(before)
	if err != nil {
		t.Errorf("%s before data is invalid hierarchical iCalendar: %v", label, err)
		return false
	}
	got, err := strictPrivateEventsCanonical(after)
	if err != nil {
		t.Errorf("%s after data is invalid hierarchical iCalendar: %v", label, err)
		return false
	}
	if got != want {
		t.Errorf("%s stored hierarchical data changed after rejected PUT", label)
		return false
	}
	return true
}

func strictPrivateCommentForgeryAttempt(ctx context.Context, t *harness.T, fixture *strictPrivateCommentClearingFixture, attendeeObject, organizerObject *strictPrivateCommentsObject, target strictPrivateCommentForgeryTarget) error {
	label := "19k.4 " + target.name
	beforeAttendee, err := strictPrivateCommentOrganizerGet(ctx, t, t.Client, attendeeObject.absolute, label+" attendee before")
	if err != nil {
		return err
	}
	beforeOrganizer, err := strictPrivateCommentOrganizerGet(ctx, t, t.Client2, organizerObject.absolute, label+" organizer before")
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
	var response *client.Response
	if target.organizerTarget {
		response, err = t.Client2.Do(ctx, client.Request{Method: http.MethodPut, Path: target.path, Body: target.body, Headers: map[string]string{"Content-Type": "text/calendar; charset=utf-8"}, NoRedirect: true})
	} else {
		response, err = t.Fixtures.RequestNoRedirect(ctx, http.MethodPut, strings.TrimPrefix(target.path, "/"), target.body, map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
	}
	if err != nil {
		return err
	}
	valid := strictPrivateCommentForgeryResponse(t, label, response, target.exactPrecondition)
	afterAttendee, err := strictPrivateCommentOrganizerGet(ctx, t, t.Client, attendeeObject.absolute, label+" attendee after")
	if err != nil {
		return err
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
	valid = strictPrivateCommentForgerySame(t, label+" attendee object", beforeAttendee, afterAttendee) && valid
	valid = strictPrivateCommentForgerySame(t, label+" organizer object", beforeOrganizer, afterOrganizer) && valid
	organizerChanges := strictPrivateCommentsDiff(t, fixture.organizer.comments, beforeOrganizerInbox, afterOrganizerInbox, label)
	if len(organizerChanges.added) != 0 {
		t.Errorf("%s produced %d organizer messages after rejected PUT, want none", label, len(organizerChanges.added))
		valid = false
	}
	if len(organizerChanges.changed) != 0 || len(organizerChanges.removed) != 0 {
		valid = false
	}
	attendeeChanges := strictPrivateCommentClearingDiff(t, fixture, beforeAttendeeInbox, afterAttendeeInbox, label)
	if len(attendeeChanges.added) != 0 {
		t.Errorf("%s produced %d attendee messages after rejected PUT, want none", label, len(attendeeChanges.added))
		valid = false
	}
	if len(attendeeChanges.changed) != 0 || len(attendeeChanges.removed) != 0 {
		valid = false
	}
	if target.create {
		cl := t.Client
		if target.organizerTarget {
			cl = t.Client2
		}
		if err := strictNotificationAbsent(ctx, cl, target.path); err != nil {
			t.Errorf("%s attempted creation remains accessible: %v", label, err)
			valid = false
		}
	}
	if !valid {
		return fmt.Errorf("%s rejection or state preservation failed", label)
	}
	t.Notef("%s preserved both objects and both Inboxes with no comment-driven reply", label)
	return nil
}

func strictPrivateCommentForgeryRun(ctx context.Context, t *harness.T) error {
	if t.Client2 == nil {
		return fmt.Errorf("19k.4 second user is unavailable: %w", fixtures.ErrUnsupported)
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
		return fmt.Errorf("19k.4 organizer discovery or attendee Inbox is unavailable: %w", fixtures.ErrUnsupported)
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
		return strictPrivateCommentForgerySetupError(t, err)
	}
	initialAttendeeInbox, err := strictPrivateCommentsSnapshotLabel(ctx, t.Client, attendeeInbox, "attendee Inbox")
	if err != nil {
		return strictPrivateCommentForgerySetupError(t, err)
	}
	attendeeBaseline, err := strictPrivateCommentOrganizerHomeSnapshot(ctx, t.Client, attendeeHome)
	if err != nil {
		return strictPrivateCommentForgerySetupError(t, err)
	}
	organizerBaseline, err := strictPrivateCommentOrganizerHomeSnapshot(ctx, t.Client2, home)
	if err != nil {
		return strictPrivateCommentForgerySetupError(t, err)
	}
	comments := &strictPrivateCommentsFixture{batch: "19k.4", organizer: organizer, attendee: t.Feats.CalendarUserAddresses[0], namespace: t.Fixtures.Namespace, inbox: inbox, initialInbox: initialOrganizerInbox, trackedInbox: map[string]bool{}, uids: map[string]bool{}}
	organizerFixture := &strictPrivateCommentOrganizerFixture{batch: "19k.4", comments: comments, attendeeHome: attendeeHome, organizerHome: home, attendeeHomeBaseline: attendeeBaseline, organizerHomeBaseline: organizerBaseline}
	fixture := &strictPrivateCommentClearingFixture{organizer: organizerFixture, attendeeInbox: attendeeInbox, attendeeInboxBaseline: initialAttendeeInbox, attendeeTrackedInbox: map[string]bool{}}
	defer func() {
		if fixture.cleaned {
			return
		}
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := strictPrivateCommentClearingCleanup(cleanupCtx, t, fixture, "19k.4 deferred cleanup"); err != nil {
			t.Notef("19k.4 deferred cleanup: %v", err)
		}
	}()
	ran := 0
	changeProfiles := 0
	for _, component := range strictPrivateCommentForgeryComponents() {
		organizerCalendar, err := strictPrivateCommentOrganizerCreateCalendar(ctx, t, organizerFixture, t.Client2, home, component, false)
		if err != nil {
			if errors.Is(err, fixtures.ErrUnsupported) {
				t.Notef("19k.4 %s organizer calendar unavailable: %v", component, err)
				continue
			}
			return err
		}
		attendeeCalendar, err := strictPrivateCommentOrganizerCreateCalendar(ctx, t, organizerFixture, t.Client, attendeeHome, component, true)
		if err != nil {
			if errors.Is(err, fixtures.ErrUnsupported) {
				t.Notef("19k.4 %s attendee calendar unavailable: %v", component, err)
				continue
			}
			return err
		}
		organizerComponents, organizerPresent, err := strictPrivateCommentOrganizerComponentsBatch(ctx, t, t.Client2, organizerCalendar, "19k.4")
		if err != nil {
			return strictPrivateCommentsSetupError(err)
		}
		attendeeComponents, attendeePresent, err := strictPrivateCommentsCalendarComponentsBatch(ctx, t, attendeeCalendar, "19k.4")
		if err != nil {
			return strictPrivateCommentsSetupError(err)
		}
		if organizerPresent && !organizerComponents[component] || attendeePresent && !attendeeComponents[component] {
			t.Notef("19k.4 %s variants skipped: component is not advertised on both calendars", component)
			continue
		}
		uid := t.Fixtures.Path("strict-private-comments-forgery-"+strings.ToLower(component)) + "@caldavtest.local"
		organizerObject, err := strictPrivateCommentOrganizerBaseline(ctx, t, organizerFixture, organizerCalendar, component, uid, organizer, comments.attendee)
		if err != nil {
			if errors.Is(err, fixtures.ErrUnsupported) {
				t.Notef("19k.4 %s organizer baseline unavailable: %v", component, err)
				continue
			}
			return err
		}
		var journalBefore map[string][]byte
		if component == "VJOURNAL" {
			journalBefore, err = strictPrivateCommentsOperationalSnapshot(ctx, t, comments, "19k.4 VJOURNAL baseline before")
			if err != nil {
				return err
			}
		}
		attendeeObject, err := strictPrivateCommentsBaselineWithUID(ctx, t, comments, attendeeCalendar, component, uid)
		if err != nil {
			if errors.Is(err, fixtures.ErrUnsupported) {
				t.Notef("19k.4 %s attendee baseline unavailable: %v", component, err)
				continue
			}
			return err
		}
		if component == "VJOURNAL" {
			journalAfter, err := strictPrivateCommentsOperationalSnapshot(ctx, t, comments, "19k.4 VJOURNAL baseline after")
			if err != nil {
				return err
			}
			changes := strictForceSendDiff(t, journalBefore, journalAfter, func(href string) { comments.trackedInbox[href] = true })
			if len(changes.added) != 0 || len(changes.changed) != 0 || len(changes.removed) != 0 {
				t.Errorf("19k.4 VJOURNAL baseline produced scheduling changes despite frozen RFC 2446 having no VJOURNAL REPLY: added=%q changed=%q removed=%q", changes.added, changes.changed, changes.removed)
				return fmt.Errorf("19k.4 VJOURNAL baseline scheduling message differs")
			}
			t.Notef("19k.4 VJOURNAL covers duplicate PUT rejection only; frozen RFC 2446 defines no VJOURNAL REPLY for server-owned comment creation")
		}
		privateDuplicate, err := strictPrivateCommentForgeryDuplicateBody(attendeeObject.body, component, strictPrivateCommentProperty, "", comments.attendee, false)
		if err != nil {
			return err
		}
		if err := strictPrivateCommentForgeryAttempt(ctx, t, fixture, attendeeObject, organizerObject, strictPrivateCommentForgeryTarget{name: component + " duplicate PRIVATE-COMMENT overwrite", path: attendeeObject.absolute, body: privateDuplicate}); err != nil {
			return err
		}
		privateUID := t.Fixtures.Path("strict-private-comments-forgery-duplicate-private-"+strings.ToLower(component)) + "@caldavtest.local"
		privatePath := fixtures.JoinPath(attendeeCalendar, "duplicate-private.ics")
		if err := strictNotificationAbsent(ctx, t.Client, privatePath); err != nil {
			return err
		}
		t.Fixtures.Track(strings.TrimPrefix(privatePath, "/"))
		comments.objects = append(comments.objects, privatePath)
		comments.uids[privateUID] = true
		privateCreate, err := strictPrivateCommentForgeryDuplicateBody(attendeeObject.body, component, strictPrivateCommentProperty, privateUID, comments.attendee, false)
		if err != nil {
			return err
		}
		if err := strictPrivateCommentForgeryAttempt(ctx, t, fixture, attendeeObject, organizerObject, strictPrivateCommentForgeryTarget{name: component + " duplicate PRIVATE-COMMENT create", path: privatePath, body: privateCreate, create: true}); err != nil {
			return err
		}
		attendeeDuplicate, err := strictPrivateCommentForgeryDuplicateBody(organizerObject.body, component, strictPrivateAttendeeCommentProperty, "", comments.attendee, false)
		if err != nil {
			return err
		}
		if err := strictPrivateCommentForgeryAttempt(ctx, t, fixture, attendeeObject, organizerObject, strictPrivateCommentForgeryTarget{name: component + " duplicate ATTENDEE-COMMENT overwrite", path: organizerObject.absolute, body: attendeeDuplicate, organizerTarget: true}); err != nil {
			return err
		}
		attendeeUID := t.Fixtures.Path("strict-private-comments-forgery-duplicate-attendee-"+strings.ToLower(component)) + "@caldavtest.local"
		attendeePath := fixtures.JoinPath(organizerCalendar, "duplicate-attendee.ics")
		if err := strictNotificationAbsent(ctx, t.Client2, attendeePath); err != nil {
			return err
		}
		organizerFixture.organizerObjects = append(organizerFixture.organizerObjects, attendeePath)
		comments.uids[attendeeUID] = true
		attendeeCreate, err := strictPrivateCommentForgeryDuplicateBody(organizerObject.body, component, strictPrivateAttendeeCommentProperty, attendeeUID, comments.attendee, false)
		if err != nil {
			return err
		}
		if err := strictPrivateCommentForgeryAttempt(ctx, t, fixture, attendeeObject, organizerObject, strictPrivateCommentForgeryTarget{name: component + " duplicate ATTENDEE-COMMENT create", path: attendeePath, body: attendeeCreate, organizerTarget: true, create: true}); err != nil {
			return err
		}
		ran++
		if !strictPrivateCommentForgeryServerComponent(component) {
			continue
		}
		comment := strictPrivateCommentValue{value: "Server-owned comment for " + component, fixture: "comment-" + strings.ToLower(component)}
		if err := strictPrivateCommentOrganizerMutate(ctx, t, organizerFixture, attendeeObject, organizerObject, organizer, comments.attendee, comment, false); err != nil {
			return err
		}
		changeProfiles++
		existingDuplicate, err := strictPrivateCommentForgeryDuplicateBody(organizerObject.body, component, strictPrivateAttendeeCommentProperty, "", comments.attendee, true)
		if err != nil {
			return err
		}
		if err := strictPrivateCommentForgeryAttempt(ctx, t, fixture, attendeeObject, organizerObject, strictPrivateCommentForgeryTarget{name: component + " duplicate server-owned ATTENDEE-COMMENT", path: organizerObject.absolute, body: existingDuplicate, organizerTarget: true}); err != nil {
			return err
		}
		for _, change := range []string{"value", "dtstamp", "ref"} {
			updated, err := strictPrivateCommentForgeryChangeBody(organizerObject.body, component, change, comments.attendee)
			if err != nil {
				return err
			}
			if err := strictPrivateCommentForgeryAttempt(ctx, t, fixture, attendeeObject, organizerObject, strictPrivateCommentForgeryTarget{name: component + " client ATTENDEE-COMMENT " + change + " change", path: organizerObject.absolute, body: updated, organizerTarget: true, exactPrecondition: true}); err != nil {
				return err
			}
		}
	}
	if ran == 0 {
		return fmt.Errorf("19k.4 no VEVENT, VTODO, or VJOURNAL forgery profile is supported: %w", fixtures.ErrUnsupported)
	}
	if err := strictPrivateCommentClearingCleanup(ctx, t, fixture, "19k.4 explicit cleanup"); err != nil {
		return err
	}
	fixture.cleaned = true
	organizerFixture.cleaned = true
	t.Notef("19k.4 completed duplicate rejection for %d component profiles and server-owned change rejection for %d REPLY profiles with baseline-preserving cleanup", ran, changeProfiles)
	return nil
}
