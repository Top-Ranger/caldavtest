package groups

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/harness"
)

func strictSharingSelfNotifyActorNotifications(fixture *strictSharingNotifyFixture) string {
	if fixture.profile.actorOwner {
		return fixture.env.ownerNotifications
	}
	return fixture.env.shareeNotifications
}

func strictSharingSelfNotifyOwn(fixture *strictSharingNotifyFixture, actor bool, hrefs []string) {
	owned := fixture.flow.ownerOwned
	baseline := fixture.flow.ownerBaseline
	if actor != fixture.profile.actorOwner {
		owned = fixture.flow.shareeOwned
		baseline = fixture.flow.shareeBaseline
	}
	for _, href := range hrefs {
		if !baseline[href] {
			owned[href] = true
		}
	}
}

func strictSharingSelfNotifyOperate(ctx context.Context, t *harness.T, fixture *strictSharingNotifyFixture, operation, stage string, recipientEnabled bool) error {
	label := "19h.11a " + fixture.profile.name + " " + stage + " " + operation
	name := stage + ".ics"
	actorPath := strictSharingReadonlyPath(fixture.actorCollection(), name)
	recipientPath := strictSharingReadonlyPath(fixture.recipientCollection(), name)
	input := strictSharingDataSimple(fixture.flow.token+"-"+stage, stage+" "+operation)
	body := strictSharingDataBody(input)
	actor := fixture.actorClient(t)
	recipient := fixture.recipientClient(t)
	actorNotifications := strictSharingSelfNotifyActorNotifications(fixture)
	if operation == "created" {
		if err := strictNotificationAbsent(ctx, actor, actorPath); err != nil {
			t.Errorf("%s actor preflight: %v", label, err)
			return err
		}
		if err := strictNotificationAbsent(ctx, recipient, recipientPath); err != nil {
			t.Errorf("%s recipient preflight: %v", label, err)
			return err
		}
		if fixture.profile.actorOwner {
			t.Fixtures.Track(strings.TrimPrefix(actorPath, "/"))
		} else {
			fixture.flow.attempted = append(fixture.flow.attempted, actorPath)
		}
	}
	beforeActor, err := strictSharingSchedulingCaptureNotifications(ctx, actor, actorNotifications)
	if err != nil {
		return err
	}
	beforeRecipient, err := strictSharingNotifyCapture(ctx, t, fixture)
	if err != nil {
		return err
	}
	switch operation {
	case "created", "updated":
		response, err := actor.Do(ctx, client.Request{Method: "PUT", Path: actorPath, Body: body, Headers: map[string]string{"Content-Type": "text/calendar; charset=utf-8"}, NoRedirect: true})
		if err != nil {
			return err
		}
		strictNoteStatus(t, label+" PUT", response)
		valid := response.Status == http.StatusOK || response.Status == http.StatusNoContent
		if operation == "created" {
			valid = response.Status == http.StatusCreated
		}
		if !valid {
			t.Errorf("%s PUT returned HTTP %d", label, response.Status)
			return fmt.Errorf("shared object mutation failed")
		}
		for _, readback := range []struct {
			cl   *client.Client
			path string
		}{{actor, actorPath}, {recipient, recipientPath}} {
			stored, err := strictSharingCalendarGet(ctx, t, readback.cl, readback.path, label+" read-back")
			if err != nil {
				return err
			}
			if err := strictSharingDataValidateView(t, label+" read-back", stored, input, strictSharingDataView{}); err != nil {
				return err
			}
		}
	case "deleted":
		response, err := actor.Do(ctx, client.Request{Method: "DELETE", Path: actorPath, NoRedirect: true})
		if err != nil {
			return err
		}
		strictNoteStatus(t, label+" DELETE", response)
		if response.Status != http.StatusOK && response.Status != http.StatusNoContent {
			t.Errorf("%s DELETE returned HTTP %d", label, response.Status)
			return fmt.Errorf("shared object delete failed")
		}
		if err := strictNotificationAbsent(ctx, actor, actorPath); err != nil {
			t.Errorf("%s actor absence: %v", label, err)
			return err
		}
		if err := strictNotificationAbsent(ctx, recipient, recipientPath); err != nil {
			t.Errorf("%s recipient absence: %v", label, err)
			return err
		}
	default:
		return fmt.Errorf("unknown self-notification operation %q", operation)
	}
	afterActor, err := strictSharingSchedulingCaptureNotifications(ctx, actor, actorNotifications)
	if err != nil {
		return err
	}
	afterRecipient, err := strictSharingNotifyCapture(ctx, t, fixture)
	if err != nil {
		return err
	}
	objectPaths := []string{actorPath, recipientPath}
	collectionPaths := []string{fixture.actorCollection(), fixture.recipientCollection()}
	actorMatches := strictSharingNotifyMatch(actor, actorNotifications, beforeActor, afterActor, "any", objectPaths, collectionPaths)
	strictSharingSelfNotifyOwn(fixture, true, actorMatches)
	if len(actorMatches) != 0 {
		t.Errorf("%s generated a resource-change notification to the acting user", label)
		return fmt.Errorf("self resource-change notification was generated")
	}
	matchOperation := operation
	if !recipientEnabled {
		matchOperation = "any"
	}
	recipientMatches := strictSharingNotifyMatch(recipient, fixture.recipientNotifications(), beforeRecipient, afterRecipient, matchOperation, objectPaths, collectionPaths)
	strictSharingSelfNotifyOwn(fixture, false, recipientMatches)
	if recipientEnabled && len(recipientMatches) == 0 {
		t.Errorf("%s did not generate the other user's enabled resource-change notification", label)
		return fmt.Errorf("other user's enabled resource-change notification missing")
	}
	if !recipientEnabled && len(recipientMatches) != 0 {
		t.Errorf("%s generated a resource-change notification to the disabled user", label)
		return fmt.Errorf("disabled user's resource-change notification was generated")
	}
	return nil
}

func strictSharingSelfNotifyProfileRun(ctx context.Context, t *harness.T, env *strictSharingNotificationEnvironment, profile strictSharingNotifyProfile) error {
	fixture := &strictSharingNotifyFixture{env: env, batch: "19h.11a", profile: profile}
	stages := []string{"self", "recipient-disabled", "actor-disabled"}
	defer func() {
		if fixture.cleaned || fixture.flow == nil {
			return
		}
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := strictSharingNotifyCleanupStages(cleanupCtx, t, fixture, stages); err != nil {
			t.Errorf("19h.11a %s deferred cleanup: %v", profile.name, err)
		}
	}()
	if err := strictSharingNotifySetup(ctx, t, fixture); err != nil {
		return err
	}
	actor := fixture.actorClient(t)
	recipient := fixture.recipientClient(t)
	actorPath := fixture.actorCollection()
	recipientPath := fixture.recipientCollection()
	label := "19h.11a " + profile.name
	if err := strictSharingNotifyEstablishAbsent(ctx, t, actor, actorPath, label+" actor"); err != nil {
		return err
	}
	if err := strictSharingNotifyEstablishAbsent(ctx, t, recipient, recipientPath, label+" recipient"); err != nil {
		return err
	}
	for _, operation := range []string{"created", "updated", "deleted"} {
		if err := strictSharingSelfNotifyOperate(ctx, t, fixture, operation, "self", true); err != nil {
			return err
		}
	}
	if err := strictSharingNotifyWrite(ctx, t, recipient, recipientPath, label+" recipient disable", true, false); err != nil {
		return err
	}
	if err := strictSharingNotifyExpect(ctx, t, actor, actorPath, label+" actor remains absent", false, true); err != nil {
		return err
	}
	for _, operation := range []string{"created", "updated", "deleted"} {
		if err := strictSharingSelfNotifyOperate(ctx, t, fixture, operation, "recipient-disabled", false); err != nil {
			return err
		}
	}
	if err := strictSharingNotifyWrite(ctx, t, actor, actorPath, label+" actor disable", true, false); err != nil {
		return err
	}
	if err := strictSharingNotifyWrite(ctx, t, recipient, recipientPath, label+" recipient enable", true, true); err != nil {
		return err
	}
	if err := strictSharingNotifyExpect(ctx, t, actor, actorPath, label+" actor remains disabled", true, false); err != nil {
		return err
	}
	for _, operation := range []string{"created", "updated", "deleted"} {
		if err := strictSharingSelfNotifyOperate(ctx, t, fixture, operation, "actor-disabled", true); err != nil {
			return err
		}
	}
	if err := strictSharingNotifyWrite(ctx, t, actor, actorPath, label+" actor remove", false, false); err != nil {
		return err
	}
	if err := strictSharingNotifyExpect(ctx, t, recipient, recipientPath, label+" recipient remains enabled", true, true); err != nil {
		return err
	}
	if err := strictSharingNotifyWrite(ctx, t, recipient, recipientPath, label+" recipient remove", false, false); err != nil {
		return err
	}
	if err := strictSharingNotifyExpect(ctx, t, actor, actorPath, label+" actor remains absent", false, true); err != nil {
		return err
	}
	if err := strictSharingNotifyCleanupStages(ctx, t, fixture, stages); err != nil {
		t.Errorf("%s cleanup: %v", label, err)
		return err
	}
	fixture.flow.cleaned = true
	fixture.cleaned = true
	return nil
}

func strictSharingSelfNotifyRun(ctx context.Context, t *harness.T) error {
	env, err := strictSharingNotificationEnvironmentDiscover(ctx, t)
	if err != nil {
		return err
	}
	for _, profile := range strictSharingNotifyProfiles() {
		if err := strictSharingSelfNotifyProfileRun(ctx, t, env, profile); err != nil {
			return err
		}
	}
	return nil
}
