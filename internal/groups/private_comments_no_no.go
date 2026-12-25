package groups

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"time"

	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

func strictPrivateCommentNoNoSetupError(t *harness.T, err error) error {
	var unavailable *strictPrivateEventsPublicUnavailable
	if errors.As(err, &unavailable) {
		return strictPrivateCommentsSetupError(err)
	}
	t.Errorf("19k.3a initial scheduling state snapshot: %v", err)
	return err
}

func strictPrivateCommentNoNoAttendeeBody(body []byte, component, attendee string) ([]byte, error) {
	if properties := strictPrivateCommentOrganizerProperties(body, component, strictPrivateCommentProperty); len(properties) != 0 {
		return nil, fmt.Errorf("No/No attendee fixture contains %d private comments", len(properties))
	}
	return strictForceSendSetParameter(body, "ATTENDEE", attendee, "PARTSTAT", "ACCEPTED")
}

func strictPrivateCommentNoNoOperate(ctx context.Context, t *harness.T, fixture *strictPrivateCommentClearingFixture, attendeeObject, organizerObject *strictPrivateCommentsObject, organizer string) error {
	component := attendeeObject.component
	attendee := fixture.organizer.comments.attendee
	label := "19k.3a " + component + " No/No"
	beforeOrganizer, err := strictPrivateCommentOrganizerGet(ctx, t, t.Client2, organizerObject.absolute, label+" organizer before")
	if err != nil {
		return err
	}
	beforeMatching, beforeOther := strictPrivateCommentClearingCommentState(beforeOrganizer, component, attendee)
	if len(beforeMatching) != 0 {
		t.Errorf("%s organizer before contains %d matching attendee comments, want No state", label, len(beforeMatching))
		return fmt.Errorf("%s organizer initial state differs", label)
	}
	updated, err := strictPrivateCommentNoNoAttendeeBody(attendeeObject.body, component, attendee)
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
	organizerChanges := strictPrivateCommentsDiff(t, fixture.organizer.comments, beforeOrganizerInbox, afterOrganizerInbox, label)
	if len(organizerChanges.changed) != 0 || len(organizerChanges.removed) != 0 {
		return fmt.Errorf("%s preexisting organizer messages changed", label)
	}
	if len(organizerChanges.added) > 1 {
		t.Errorf("%s produced %d new organizer messages, want at most one normal REPLY and no comment-driven extra reply", label, len(organizerChanges.added))
		return fmt.Errorf("%s extra reply detected", label)
	}
	attendeeChanges := strictPrivateCommentClearingDiff(t, fixture, beforeAttendeeInbox, afterAttendeeInbox, label)
	if len(attendeeChanges.added) != 0 || len(attendeeChanges.changed) != 0 || len(attendeeChanges.removed) != 0 {
		t.Errorf("%s attendee Inbox changed during No/No processing", label)
		return fmt.Errorf("%s attendee Inbox changed", label)
	}
	if len(organizerChanges.added) == 1 {
		href := organizerChanges.added[0]
		if !strictPrivateCommentsVerifyReply(t, label+" normal REPLY", afterOrganizerInbox[href], attendeeObject, organizer, attendee, nil, "ACCEPTED") {
			return fmt.Errorf("%s normal REPLY validation failed", label)
		}
		t.Notef("%s observed one profile-normal REPLY and no comment-driven extra reply", label)
	} else {
		t.Notef("%s observed no normal REPLY and no comment-driven extra reply", label)
	}
	afterMatching, afterOther := strictPrivateCommentClearingCommentState(afterOrganizer, component, attendee)
	valid := strictSchedulingMatrixComponentShape(t, label+" organizer stored", afterOrganizer, component, false)
	valid = strictPrivateCommentsVerifyAddressProperties(t, label+" organizer stored", afterOrganizer, organizerObject, organizer, attendee, "") && valid
	if len(afterMatching) != 0 {
		t.Errorf("%s No/No processing created %d matching attendee comments", label, len(afterMatching))
		valid = false
	}
	if !reflect.DeepEqual(beforeOther, afterOther) {
		t.Errorf("%s No/No processing changed unrelated attendee comments", label)
		valid = false
	}
	if !valid {
		return fmt.Errorf("%s No/No organizer validation failed", label)
	}
	attendeeObject.body = stored
	organizerObject.body = afterOrganizer
	return nil
}

func strictPrivateCommentNoNoRun(ctx context.Context, t *harness.T) error {
	if t.Client2 == nil {
		return fmt.Errorf("19k.3a second user is unavailable: %w", fixtures.ErrUnsupported)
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
		return fmt.Errorf("19k.3a organizer discovery or attendee Inbox is unavailable: %w", fixtures.ErrUnsupported)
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
		return strictPrivateCommentNoNoSetupError(t, err)
	}
	initialAttendeeInbox, err := strictPrivateCommentsSnapshotLabel(ctx, t.Client, attendeeInbox, "attendee Inbox")
	if err != nil {
		return strictPrivateCommentNoNoSetupError(t, err)
	}
	attendeeBaseline, err := strictPrivateCommentOrganizerHomeSnapshot(ctx, t.Client, attendeeHome)
	if err != nil {
		return strictPrivateCommentNoNoSetupError(t, err)
	}
	organizerBaseline, err := strictPrivateCommentOrganizerHomeSnapshot(ctx, t.Client2, home)
	if err != nil {
		return strictPrivateCommentNoNoSetupError(t, err)
	}
	comments := &strictPrivateCommentsFixture{batch: "19k.3a", organizer: organizer, attendee: t.Feats.CalendarUserAddresses[0], namespace: t.Fixtures.Namespace, inbox: inbox, initialInbox: initialOrganizerInbox, trackedInbox: map[string]bool{}, uids: map[string]bool{}}
	organizerFixture := &strictPrivateCommentOrganizerFixture{batch: "19k.3a", comments: comments, attendeeHome: attendeeHome, organizerHome: home, attendeeHomeBaseline: attendeeBaseline, organizerHomeBaseline: organizerBaseline}
	fixture := &strictPrivateCommentClearingFixture{organizer: organizerFixture, attendeeInbox: attendeeInbox, attendeeInboxBaseline: initialAttendeeInbox, attendeeTrackedInbox: map[string]bool{}}
	defer func() {
		if fixture.cleaned {
			return
		}
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := strictPrivateCommentClearingCleanup(cleanupCtx, t, fixture, "19k.3a deferred cleanup"); err != nil {
			t.Notef("19k.3a deferred cleanup: %v", err)
		}
	}()
	ran := 0
	for _, component := range []string{"VEVENT", "VTODO"} {
		organizerCalendar, err := strictPrivateCommentOrganizerCreateCalendar(ctx, t, organizerFixture, t.Client2, home, component, false)
		if err != nil {
			if errors.Is(err, fixtures.ErrUnsupported) {
				t.Notef("19k.3a %s organizer calendar unavailable: %v", component, err)
				continue
			}
			return err
		}
		attendeeCalendar, err := strictPrivateCommentOrganizerCreateCalendar(ctx, t, organizerFixture, t.Client, attendeeHome, component, true)
		if err != nil {
			if errors.Is(err, fixtures.ErrUnsupported) {
				t.Notef("19k.3a %s attendee calendar unavailable: %v", component, err)
				continue
			}
			return err
		}
		organizerComponents, organizerPresent, err := strictPrivateCommentOrganizerComponentsBatch(ctx, t, t.Client2, organizerCalendar, "19k.3a")
		if err != nil {
			return strictPrivateCommentsSetupError(err)
		}
		attendeeComponents, attendeePresent, err := strictPrivateCommentsCalendarComponentsBatch(ctx, t, attendeeCalendar, "19k.3a")
		if err != nil {
			return strictPrivateCommentsSetupError(err)
		}
		if organizerPresent && !organizerComponents[component] || attendeePresent && !attendeeComponents[component] {
			t.Notef("19k.3a %s variants skipped: component is not advertised on both calendars", component)
			continue
		}
		uid := t.Fixtures.Path("strict-private-comments-no-no-"+strings.ToLower(component)) + "@caldavtest.local"
		organizerObject, err := strictPrivateCommentOrganizerBaseline(ctx, t, organizerFixture, organizerCalendar, component, uid, organizer, comments.attendee)
		if err != nil {
			if errors.Is(err, fixtures.ErrUnsupported) {
				t.Notef("19k.3a %s organizer baseline unavailable: %v", component, err)
				continue
			}
			return err
		}
		attendeeObject, err := strictPrivateCommentsBaselineWithUID(ctx, t, comments, attendeeCalendar, component, uid)
		if err != nil {
			if errors.Is(err, fixtures.ErrUnsupported) {
				t.Notef("19k.3a %s attendee baseline unavailable: %v", component, err)
				continue
			}
			return err
		}
		if err := strictPrivateCommentNoNoOperate(ctx, t, fixture, attendeeObject, organizerObject, organizer); err != nil {
			return err
		}
		ran++
	}
	if ran == 0 {
		return fmt.Errorf("19k.3a no VEVENT or VTODO No/No profile is supported: %w", fixtures.ErrUnsupported)
	}
	if err := strictPrivateCommentClearingCleanup(ctx, t, fixture, "19k.3a explicit cleanup"); err != nil {
		return err
	}
	fixture.cleaned = true
	organizerFixture.cleaned = true
	t.Notef("19k.3a completed No/No processing for %d component profiles with baseline-preserving cleanup", ran)
	return nil
}
