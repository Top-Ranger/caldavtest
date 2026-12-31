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

type strictSharingReadonlyProfile struct {
	name      string
	operation string
}

type strictSharingReadonlyFixture struct {
	env     *strictSharingSchedulingEnvironment
	cleanup *strictSharingSchedulingCleanup
	mount   *strictSharingSchedulingMount
	profile strictSharingReadonlyProfile
	uid     string
	cleaned bool
}

type strictSharingReadonlyObject struct {
	label string
	cl    *client.Client
	path  string
}

type strictSharingReadonlyState struct {
	objects    map[string][]byte
	scheduling strictSharingSchedulingState
}

func strictSharingReadonlyProfiles() []strictSharingReadonlyProfile {
	return []strictSharingReadonlyProfile{
		{name: "create", operation: "PUT-create"},
		{name: "overwrite", operation: "PUT-overwrite"},
		{name: "delete", operation: "DELETE"},
		{name: "move", operation: "MOVE"},
		{name: "copy", operation: "COPY"},
	}
}

func strictSharingReadonlyPath(collection, name string) string {
	return strings.TrimSuffix(collection, "/") + "/" + name
}

func strictSharingReadonlySetup(ctx context.Context, t *harness.T, env *strictSharingSchedulingEnvironment, cleanup *strictSharingSchedulingCleanup, profile strictSharingReadonlyProfile) (*strictSharingSchedulingMount, error) {
	name := "strict-sharing-readonly-" + profile.name
	calendar, err := strictAvailabilityCalendar(ctx, t, name, "VEVENT")
	if err != nil {
		return nil, err
	}
	if err := strictSharingCalendarAllowed(ctx, t, calendar); err != nil {
		return nil, err
	}
	ownerResources, err := strictSharingNotificationResources(ctx, t.Client, env.sharing.ownerNotifications)
	if err != nil {
		return nil, err
	}
	shareeResources, err := strictSharingNotificationResources(ctx, t.Client2, env.sharing.shareeNotifications)
	if err != nil {
		return nil, err
	}
	homeBaseline, err := strictSharingHomeBaseline(ctx, t, env.sharing.home)
	if err != nil {
		return nil, err
	}
	flow := &strictSharingNotificationFlow{
		env: env.sharing, calendar: calendar, token: t.Fixtures.Path(name),
		ownerBaseline: strictSharingNotificationBaseline(ownerResources), shareeBaseline: strictSharingNotificationBaseline(shareeResources),
		ownerSeen: map[string]string{}, shareeSeen: map[string]string{}, ownerOwned: map[string]bool{}, shareeOwned: map[string]bool{},
	}
	cleanup.flow = flow
	label := "19h.9d " + profile.name
	if err := strictSharingPostOwner(ctx, t, calendar, csShareBody(env.sharing.sharee, "Sharee", "read"), label+" CS:share"); err != nil {
		return nil, err
	}
	initialStatus, _, found, err := csInviteUserState(ctx, t, calendar, env.sharing.sharee)
	if err != nil {
		return nil, err
	}
	if !found {
		t.Errorf("%s owner invite omitted the sharee", label)
		return nil, fmt.Errorf("sharee invite missing")
	}
	if initialStatus != "invite-noresponse" && initialStatus != "invite-accepted" {
		return nil, sharingUnsupported("accepted sharee mount is unavailable for initial status " + initialStatus)
	}
	invitation, _, err := strictSharingFindNotification(ctx, t.Client2, env.sharing.shareeNotifications, "invite-notification", initialStatus, flow.token, flow.shareeSeen, flow.shareeOwned)
	if err != nil {
		t.Errorf("%s required invitation: %v", label, err)
		return nil, err
	}
	if initialStatus == "invite-noresponse" {
		if err := strictSharingIsolationAcceptLabel(ctx, t, flow, invitation.uid, label+" invite-reply accept"); err != nil {
			return nil, err
		}
	} else {
		t.Notef("%s server uses instant-accepted sharing", label)
	}
	mount, err := strictSharingDiscoverMount(ctx, t, flow, homeBaseline)
	if err != nil {
		return nil, err
	}
	flow.mount = mount.href
	if err := strictSharingCheckResourceType(t, label+" mount", mount.resourcetype, false, true); err != nil {
		return nil, err
	}
	status, access, found, err := csInviteUserState(ctx, t, calendar, env.sharing.sharee)
	if err != nil {
		return nil, err
	}
	if !found || status != "invite-accepted" || access != "read" {
		t.Errorf("%s accepted invite state = status %q access %q found %v, want accepted read", label, status, access, found)
		return nil, fmt.Errorf("read-only accepted share is unavailable")
	}
	ownerPath, err := strictSharingResolvePath(t.Client, "/", "/"+calendar)
	if err != nil {
		return nil, err
	}
	mountPath, err := strictSharingResolvePath(t.Client2, env.sharing.home, mount.href)
	if err != nil {
		return nil, err
	}
	return &strictSharingSchedulingMount{ownerPath: ownerPath, mountPath: mountPath, properties: mount}, nil
}

func strictSharingReadonlyCapture(ctx context.Context, t *harness.T, fixture *strictSharingReadonlyFixture, objects []strictSharingReadonlyObject, collections []strictSharingSchedulingCollection) (strictSharingReadonlyState, error) {
	state := strictSharingReadonlyState{objects: map[string][]byte{}}
	scheduling, err := strictSharingSchedulingCaptureState(ctx, fixture.env, collections)
	if err != nil {
		return state, err
	}
	state.scheduling = scheduling
	for _, object := range objects {
		body, err := strictSharingCalendarGet(ctx, t, object.cl, object.path, "19h.9d "+fixture.profile.name+" snapshot "+object.label)
		if err != nil {
			return state, err
		}
		state.objects[object.label] = body
	}
	return state, nil
}

func strictSharingReadonlyValidatePair(t *harness.T, state strictSharingReadonlyState, ownerKey, shareeKey, label string, input strictSharingDataInput, ownerView, shareeView strictSharingDataView) error {
	ownerBody, ok := state.objects[ownerKey]
	if !ok {
		return fmt.Errorf("%s owner snapshot missing", label)
	}
	shareeBody, ok := state.objects[shareeKey]
	if !ok {
		return fmt.Errorf("%s sharee snapshot missing", label)
	}
	if err := strictSharingDataValidateView(t, label+" owner", ownerBody, input, ownerView); err != nil {
		return err
	}
	if err := strictSharingDataValidateView(t, label+" sharee", shareeBody, input, shareeView); err != nil {
		return err
	}
	if !strictSharingDataSameProjection(ownerBody, shareeBody) {
		t.Errorf("%s shared projection differs", label)
		return fmt.Errorf("shared projection differs")
	}
	return nil
}

func strictSharingReadonlyReadPair(ctx context.Context, t *harness.T, ownerPath, mountPath, label string, input strictSharingDataInput, ownerView, shareeView strictSharingDataView) ([]byte, []byte, error) {
	ownerBody, err := strictSharingCalendarGet(ctx, t, t.Client, ownerPath, label+" owner GET")
	if err != nil {
		return nil, nil, err
	}
	shareeBody, err := strictSharingCalendarGet(ctx, t, t.Client2, mountPath, label+" sharee GET")
	if err != nil {
		return nil, nil, err
	}
	state := strictSharingReadonlyState{objects: map[string][]byte{"owner": ownerBody, "sharee": shareeBody}}
	if err := strictSharingReadonlyValidatePair(t, state, "owner", "sharee", label, input, ownerView, shareeView); err != nil {
		return nil, nil, err
	}
	return ownerBody, shareeBody, nil
}

func strictSharingReadonlyExpectUnchanged(t *harness.T, label string, before, after strictSharingReadonlyState) {
	for key, oldBody := range before.objects {
		newBody, ok := after.objects[key]
		if !ok {
			t.Errorf("%s object %s missing after rejected operation", label, key)
			continue
		}
		if !ical.EqualUnordered(oldBody, newBody) {
			t.Errorf("%s object %s changed after rejected operation", label, key)
		}
	}
	strictSharingSchedulingExpectState(t, label, before.scheduling, after.scheduling)
}

func strictSharingReadonlyPutControl(ctx context.Context, t *harness.T, fixture *strictSharingReadonlyFixture, path string, input strictSharingDataInput) error {
	label := "19h.9d " + fixture.profile.name + " owned PUT control"
	body := strictSharingDataBody(input)
	response, err := strictSharingSchedulingPut(ctx, t, fixture.cleanup, path, body, label)
	if err != nil {
		return err
	}
	if response.Status != http.StatusCreated {
		t.Errorf("%s returned HTTP %d, want 201", label, response.Status)
		return fmt.Errorf("owned PUT control returned HTTP %d", response.Status)
	}
	if !strictSharingSchedulingExpectObject(ctx, t, t.Client2, path, label+" read-back", body) {
		return fmt.Errorf("owned PUT control read-back differs")
	}
	return nil
}

func strictSharingReadonlyTransfer(ctx context.Context, t *harness.T, fixture *strictSharingReadonlyFixture, method, source, destination, label string) (*client.Response, error) {
	source, err := strictSharingResolvePath(t.Client2, "/", source)
	if err != nil {
		return nil, err
	}
	destination, err = strictSharingResolvePath(t.Client2, "/", destination)
	if err != nil {
		return nil, err
	}
	if err := strictNotificationAbsent(ctx, t.Client2, destination); err != nil {
		t.Errorf("%s destination preflight: %v", label, err)
		return nil, err
	}
	fixture.cleanup.flow.attempted = append(fixture.cleanup.flow.attempted, destination)
	destinationURL := strings.TrimSuffix(t.Client2.Root(), "/") + "/" + strings.TrimPrefix(destination, "/")
	response, err := t.Client2.Do(ctx, client.Request{Method: method, Path: source, Headers: map[string]string{"Destination": destinationURL, "Overwrite": "F"}, NoRedirect: true})
	if err != nil {
		return nil, err
	}
	strictNoteStatus(t, label, response)
	return response, nil
}

func strictSharingReadonlyRejected(t *harness.T, label string, response *client.Response) error {
	if strictSharingSchedulingRejected(t, label, response) {
		return nil
	}
	return fmt.Errorf("%s was not rejected", label)
}

func strictSharingReadonlyCreate(ctx context.Context, t *harness.T, fixture *strictSharingReadonlyFixture) error {
	label := "19h.9d create"
	ownerObject := strictSharingReadonlyPath(fixture.mount.ownerPath, "keep.ics")
	mountObject := strictSharingReadonlyPath(fixture.mount.mountPath, "keep.ics")
	input := strictSharingDataSimple(fixture.uid+"-keep", "Keep shared")
	if err := strictAvailabilityPut(ctx, t, strings.TrimPrefix(ownerObject, "/"), strictSharingDataBody(input), label+" owner fixture"); err != nil {
		return err
	}
	owned, err := strictSharingSchedulingCreateOwnedCalendar(ctx, t, fixture.env, fixture.cleanup, "strict-sharing-readonly-"+fixture.profile.name+"-create-control")
	if err != nil {
		return err
	}
	controlPath := strictSharingReadonlyPath(owned, "control.ics")
	controlInput := strictSharingDataSimple(fixture.uid+"-owned-control", "Owned PUT control")
	if err := strictSharingReadonlyPutControl(ctx, t, fixture, controlPath, controlInput); err != nil {
		return err
	}
	objects := []strictSharingReadonlyObject{
		{label: "owner", cl: t.Client, path: ownerObject},
		{label: "sharee", cl: t.Client2, path: mountObject},
		{label: "control", cl: t.Client2, path: controlPath},
	}
	collections := strictSharingSchedulingCollections(t, fixture.env, fixture.mount,
		strictSharingSchedulingCollection{label: "owned PUT control", cl: t.Client2, path: owned},
	)
	before, err := strictSharingReadonlyCapture(ctx, t, fixture, objects, collections)
	if err != nil {
		return err
	}
	zero := strictSharingDataView{}
	if err := strictSharingReadonlyValidatePair(t, before, "owner", "sharee", label+" before", input, zero, zero); err != nil {
		return err
	}
	targetOwner := strictSharingReadonlyPath(fixture.mount.ownerPath, "forbidden-create.ics")
	targetMount := strictSharingReadonlyPath(fixture.mount.mountPath, "forbidden-create.ics")
	if err := strictSharingDataExpectAbsent(ctx, t, t.Client, targetOwner, label+" owner preflight"); err != nil {
		return err
	}
	forbidden := strictSharingDataSimple(fixture.uid+"-forbidden", "Forbidden shared create")
	response, err := strictSharingSchedulingPut(ctx, t, fixture.cleanup, targetMount, strictSharingDataBody(forbidden), label+" shared PUT")
	if err != nil {
		return err
	}
	if err := strictSharingReadonlyRejected(t, label+" shared PUT", response); err != nil {
		return err
	}
	after, err := strictSharingReadonlyCapture(ctx, t, fixture, objects, collections)
	if err != nil {
		return err
	}
	if err := strictSharingReadonlyValidatePair(t, after, "owner", "sharee", label+" after", input, zero, zero); err != nil {
		return err
	}
	strictSharingReadonlyExpectUnchanged(t, label, before, after)
	if err := strictSharingDataExpectAbsent(ctx, t, t.Client, targetOwner, label+" owner absence"); err != nil {
		return err
	}
	return strictSharingDataExpectAbsent(ctx, t, t.Client2, targetMount, label+" sharee absence")
}

func strictSharingReadonlyOverwrite(ctx context.Context, t *harness.T, fixture *strictSharingReadonlyFixture) error {
	label := "19h.9d overwrite"
	ownerObject := strictSharingReadonlyPath(fixture.mount.ownerPath, "overwrite.ics")
	mountObject := strictSharingReadonlyPath(fixture.mount.mountPath, "overwrite.ics")
	input := strictSharingDataBaseline(fixture.uid + "-overwrite")
	input.transp = "OPAQUE"
	input.alarm = strictSharingDataOwnerAlarm
	if err := strictAvailabilityPut(ctx, t, strings.TrimPrefix(ownerObject, "/"), strictSharingDataBody(input), label+" owner fixture"); err != nil {
		return err
	}
	ownerView, shareeView := strictSharingDataOverwriteViews(false)
	_, shareeBody, err := strictSharingReadonlyReadPair(ctx, t, ownerObject, mountObject, label+" initial", input, ownerView, shareeView)
	if err != nil {
		return err
	}
	controlBody, err := strictSharingDataSetTransp(shareeBody, "TRANSPARENT")
	if err != nil {
		return err
	}
	controlBody, err = strictSharingDataAppendAlarm(controlBody, strictSharingDataShareeAlarm)
	if err != nil {
		return err
	}
	if err := strictSharingDataPut(ctx, t, t.Client2, mountObject, controlBody, label+" per-user calendar control", false); err != nil {
		return err
	}
	ownerView, shareeView = strictSharingDataOverwriteViews(true)
	if _, _, err := strictSharingReadonlyReadPair(ctx, t, ownerObject, mountObject, label+" per-user control", input, ownerView, shareeView); err != nil {
		return err
	}
	properties := strictSharingPerUserProperties()
	if len(properties) == 0 {
		return fmt.Errorf("per-user WebDAV property matrix is empty")
	}
	property := properties[0]
	if err := strictSharingPerUserWriteLabel(ctx, t, t.Client2, fixture.mount.mountPath, label+" per-user WebDAV control", property.name, property.sharee); err != nil {
		return err
	}
	objects := []strictSharingReadonlyObject{
		{label: "owner", cl: t.Client, path: ownerObject},
		{label: "sharee", cl: t.Client2, path: mountObject},
	}
	collections := strictSharingSchedulingCollections(t, fixture.env, fixture.mount)
	before, err := strictSharingReadonlyCapture(ctx, t, fixture, objects, collections)
	if err != nil {
		return err
	}
	if err := strictSharingReadonlyValidatePair(t, before, "owner", "sharee", label+" before", input, ownerView, shareeView); err != nil {
		return err
	}
	forbidden, err := strictSharingDataEdit(before.objects["sharee"], "SUMMARY", "modify", "Forbidden shared overwrite")
	if err != nil {
		return err
	}
	response, err := t.Client2.Do(ctx, client.Request{Method: "PUT", Path: mountObject, Body: forbidden, Headers: map[string]string{"Content-Type": "text/calendar; charset=utf-8"}, NoRedirect: true})
	if err != nil {
		return err
	}
	if err := strictSharingReadonlyRejected(t, label+" shared PUT", response); err != nil {
		return err
	}
	after, err := strictSharingReadonlyCapture(ctx, t, fixture, objects, collections)
	if err != nil {
		return err
	}
	if err := strictSharingReadonlyValidatePair(t, after, "owner", "sharee", label+" after", input, ownerView, shareeView); err != nil {
		return err
	}
	strictSharingReadonlyExpectUnchanged(t, label, before, after)
	value, present, err := strictSharingPerUserRead(ctx, t.Client2, fixture.mount.mountPath, property.name)
	if err != nil {
		return err
	}
	if !present || value != property.sharee {
		t.Errorf("%s per-user WebDAV value = %q present=%v, want %q", label, value, present, property.sharee)
		return fmt.Errorf("per-user WebDAV control was not preserved")
	}
	return nil
}

func strictSharingReadonlyDelete(ctx context.Context, t *harness.T, fixture *strictSharingReadonlyFixture) error {
	label := "19h.9d delete"
	ownerObject := strictSharingReadonlyPath(fixture.mount.ownerPath, "delete.ics")
	mountObject := strictSharingReadonlyPath(fixture.mount.mountPath, "delete.ics")
	ownerKeep := strictSharingReadonlyPath(fixture.mount.ownerPath, "keep.ics")
	mountKeep := strictSharingReadonlyPath(fixture.mount.mountPath, "keep.ics")
	input := strictSharingDataSimple(fixture.uid+"-delete", "Delete shared")
	keep := strictSharingDataSimple(fixture.uid+"-keep", "Keep shared")
	for _, object := range []struct {
		path  string
		input strictSharingDataInput
	}{{ownerObject, input}, {ownerKeep, keep}} {
		if err := strictAvailabilityPut(ctx, t, strings.TrimPrefix(object.path, "/"), strictSharingDataBody(object.input), label+" owner fixture"); err != nil {
			return err
		}
	}
	owned, err := strictSharingSchedulingCreateOwnedCalendar(ctx, t, fixture.env, fixture.cleanup, "strict-sharing-readonly-"+fixture.profile.name+"-delete-control")
	if err != nil {
		return err
	}
	controlPath := strictSharingReadonlyPath(owned, "control.ics")
	if err := strictSharingReadonlyPutControl(ctx, t, fixture, controlPath, strictSharingDataSimple(fixture.uid+"-owned-control", "Owned DELETE control")); err != nil {
		return err
	}
	response, err := t.Client2.Do(ctx, client.Request{Method: "DELETE", Path: controlPath, NoRedirect: true})
	if err != nil {
		return err
	}
	strictNoteStatus(t, label+" owned DELETE control", response)
	if response.Status != http.StatusOK && response.Status != http.StatusNoContent {
		t.Errorf("%s owned DELETE control returned HTTP %d, want 200/204", label, response.Status)
		return fmt.Errorf("owned DELETE control returned HTTP %d", response.Status)
	}
	if err := strictSharingDataExpectAbsent(ctx, t, t.Client2, controlPath, label+" owned DELETE absence"); err != nil {
		return err
	}
	objects := []strictSharingReadonlyObject{
		{label: "owner", cl: t.Client, path: ownerObject},
		{label: "sharee", cl: t.Client2, path: mountObject},
		{label: "ownerKeep", cl: t.Client, path: ownerKeep},
		{label: "shareeKeep", cl: t.Client2, path: mountKeep},
	}
	collections := strictSharingSchedulingCollections(t, fixture.env, fixture.mount,
		strictSharingSchedulingCollection{label: "owned DELETE control", cl: t.Client2, path: owned},
	)
	before, err := strictSharingReadonlyCapture(ctx, t, fixture, objects, collections)
	if err != nil {
		return err
	}
	zero := strictSharingDataView{}
	if err := strictSharingReadonlyValidatePair(t, before, "owner", "sharee", label+" before", input, zero, zero); err != nil {
		return err
	}
	if err := strictSharingReadonlyValidatePair(t, before, "ownerKeep", "shareeKeep", label+" keep before", keep, zero, zero); err != nil {
		return err
	}
	response, err = t.Client2.Do(ctx, client.Request{Method: "DELETE", Path: mountObject, NoRedirect: true})
	if err != nil {
		return err
	}
	if err := strictSharingReadonlyRejected(t, label+" shared DELETE", response); err != nil {
		return err
	}
	after, err := strictSharingReadonlyCapture(ctx, t, fixture, objects, collections)
	if err != nil {
		return err
	}
	if err := strictSharingReadonlyValidatePair(t, after, "owner", "sharee", label+" after", input, zero, zero); err != nil {
		return err
	}
	if err := strictSharingReadonlyValidatePair(t, after, "ownerKeep", "shareeKeep", label+" keep after", keep, zero, zero); err != nil {
		return err
	}
	strictSharingReadonlyExpectUnchanged(t, label, before, after)
	return nil
}

func strictSharingReadonlyMove(ctx context.Context, t *harness.T, fixture *strictSharingReadonlyFixture) error {
	label := "19h.9d move"
	ownerObject := strictSharingReadonlyPath(fixture.mount.ownerPath, "move.ics")
	mountObject := strictSharingReadonlyPath(fixture.mount.mountPath, "move.ics")
	input := strictSharingDataSimple(fixture.uid+"-move", "Move shared")
	body := strictSharingDataBody(input)
	if err := strictAvailabilityPut(ctx, t, strings.TrimPrefix(ownerObject, "/"), body, label+" owner fixture"); err != nil {
		return err
	}
	ownedSource, err := strictSharingSchedulingCreateOwnedCalendar(ctx, t, fixture.env, fixture.cleanup, "strict-sharing-readonly-"+fixture.profile.name+"-move-source")
	if err != nil {
		return err
	}
	ownedDestination, err := strictSharingSchedulingCreateOwnedCalendar(ctx, t, fixture.env, fixture.cleanup, "strict-sharing-readonly-"+fixture.profile.name+"-move-destination")
	if err != nil {
		return err
	}
	controlSource := strictSharingReadonlyPath(ownedSource, "control.ics")
	controlDestination := strictSharingReadonlyPath(ownedDestination, "control.ics")
	controlInput := strictSharingDataSimple(fixture.uid+"-owned-control", "Owned MOVE control")
	controlBody := strictSharingDataBody(controlInput)
	if err := strictSharingReadonlyPutControl(ctx, t, fixture, controlSource, controlInput); err != nil {
		return err
	}
	response, err := strictSharingReadonlyTransfer(ctx, t, fixture, "MOVE", controlSource, controlDestination, label+" owned MOVE control")
	if err != nil {
		return err
	}
	if response.Status != http.StatusCreated && response.Status != http.StatusNoContent {
		t.Errorf("%s owned MOVE control returned HTTP %d, want 201/204", label, response.Status)
		return fmt.Errorf("owned MOVE control returned HTTP %d", response.Status)
	}
	if err := strictSharingDataExpectAbsent(ctx, t, t.Client2, controlSource, label+" owned MOVE source absence"); err != nil {
		return err
	}
	if !strictSharingSchedulingExpectObject(ctx, t, t.Client2, controlDestination, label+" owned MOVE read-back", controlBody) {
		return fmt.Errorf("owned MOVE control read-back differs")
	}
	objects := []strictSharingReadonlyObject{
		{label: "owner", cl: t.Client, path: ownerObject},
		{label: "sharee", cl: t.Client2, path: mountObject},
		{label: "control", cl: t.Client2, path: controlDestination},
	}
	collections := strictSharingSchedulingCollections(t, fixture.env, fixture.mount,
		strictSharingSchedulingCollection{label: "owned MOVE source", cl: t.Client2, path: ownedSource},
		strictSharingSchedulingCollection{label: "owned MOVE destination", cl: t.Client2, path: ownedDestination},
	)
	before, err := strictSharingReadonlyCapture(ctx, t, fixture, objects, collections)
	if err != nil {
		return err
	}
	zero := strictSharingDataView{}
	if err := strictSharingReadonlyValidatePair(t, before, "owner", "sharee", label+" before", input, zero, zero); err != nil {
		return err
	}
	target := strictSharingReadonlyPath(ownedDestination, "forbidden-move.ics")
	response, err = strictSharingReadonlyTransfer(ctx, t, fixture, "MOVE", mountObject, target, label+" shared MOVE")
	if err != nil {
		return err
	}
	if err := strictSharingReadonlyRejected(t, label+" shared MOVE", response); err != nil {
		return err
	}
	after, err := strictSharingReadonlyCapture(ctx, t, fixture, objects, collections)
	if err != nil {
		return err
	}
	if err := strictSharingReadonlyValidatePair(t, after, "owner", "sharee", label+" after", input, zero, zero); err != nil {
		return err
	}
	strictSharingReadonlyExpectUnchanged(t, label, before, after)
	return strictSharingDataExpectAbsent(ctx, t, t.Client2, target, label+" destination absence")
}

func strictSharingReadonlyCopy(ctx context.Context, t *harness.T, fixture *strictSharingReadonlyFixture) error {
	label := "19h.9d copy"
	ownerObject := strictSharingReadonlyPath(fixture.mount.ownerPath, "copy.ics")
	mountObject := strictSharingReadonlyPath(fixture.mount.mountPath, "copy.ics")
	input := strictSharingDataSimple(fixture.uid+"-copy", "Copy shared")
	if err := strictAvailabilityPut(ctx, t, strings.TrimPrefix(ownerObject, "/"), strictSharingDataBody(input), label+" owner fixture"); err != nil {
		return err
	}
	ownedSource, err := strictSharingSchedulingCreateOwnedCalendar(ctx, t, fixture.env, fixture.cleanup, "strict-sharing-readonly-"+fixture.profile.name+"-copy-source")
	if err != nil {
		return err
	}
	ownedDestination, err := strictSharingSchedulingCreateOwnedCalendar(ctx, t, fixture.env, fixture.cleanup, "strict-sharing-readonly-"+fixture.profile.name+"-copy-destination")
	if err != nil {
		return err
	}
	controlSource := strictSharingReadonlyPath(ownedSource, "source.ics")
	controlDestination := strictSharingReadonlyPath(ownedDestination, "destination.ics")
	controlInput := strictSharingDataSimple(fixture.uid+"-owned-control", "Owned COPY control")
	controlBody := strictSharingDataBody(controlInput)
	if err := strictSharingReadonlyPutControl(ctx, t, fixture, controlSource, controlInput); err != nil {
		return err
	}
	response, err := strictSharingReadonlyTransfer(ctx, t, fixture, "COPY", controlSource, controlDestination, label+" owned COPY control")
	if err != nil {
		return err
	}
	if response.Status != http.StatusCreated && response.Status != http.StatusNoContent {
		t.Errorf("%s owned COPY control returned HTTP %d, want 201/204", label, response.Status)
		return fmt.Errorf("owned COPY control returned HTTP %d", response.Status)
	}
	for _, path := range []string{controlSource, controlDestination} {
		if !strictSharingSchedulingExpectObject(ctx, t, t.Client2, path, label+" owned COPY read-back", controlBody) {
			return fmt.Errorf("owned COPY control read-back differs")
		}
	}
	objects := []strictSharingReadonlyObject{
		{label: "owner", cl: t.Client, path: ownerObject},
		{label: "sharee", cl: t.Client2, path: mountObject},
		{label: "controlSource", cl: t.Client2, path: controlSource},
		{label: "controlDestination", cl: t.Client2, path: controlDestination},
	}
	collections := strictSharingSchedulingCollections(t, fixture.env, fixture.mount,
		strictSharingSchedulingCollection{label: "owned COPY source", cl: t.Client2, path: ownedSource},
		strictSharingSchedulingCollection{label: "owned COPY destination", cl: t.Client2, path: ownedDestination},
	)
	before, err := strictSharingReadonlyCapture(ctx, t, fixture, objects, collections)
	if err != nil {
		return err
	}
	zero := strictSharingDataView{}
	if err := strictSharingReadonlyValidatePair(t, before, "owner", "sharee", label+" before", input, zero, zero); err != nil {
		return err
	}
	target := strictSharingReadonlyPath(fixture.mount.mountPath, "forbidden-copy.ics")
	response, err = strictSharingReadonlyTransfer(ctx, t, fixture, "COPY", mountObject, target, label+" shared COPY")
	if err != nil {
		return err
	}
	if err := strictSharingReadonlyRejected(t, label+" shared COPY", response); err != nil {
		return err
	}
	after, err := strictSharingReadonlyCapture(ctx, t, fixture, objects, collections)
	if err != nil {
		return err
	}
	if err := strictSharingReadonlyValidatePair(t, after, "owner", "sharee", label+" after", input, zero, zero); err != nil {
		return err
	}
	strictSharingReadonlyExpectUnchanged(t, label, before, after)
	if err := strictSharingDataExpectAbsent(ctx, t, t.Client, strictSharingReadonlyPath(fixture.mount.ownerPath, "forbidden-copy.ics"), label+" owner destination absence"); err != nil {
		return err
	}
	return strictSharingDataExpectAbsent(ctx, t, t.Client2, target, label+" sharee destination absence")
}

func strictSharingReadonlyProfileRun(ctx context.Context, t *harness.T, sharing *strictSharingNotificationEnvironment, profile strictSharingReadonlyProfile) error {
	env := &strictSharingSchedulingEnvironment{sharing: sharing, ownerClient: t.Client, shareeClient: t.Client2}
	cleanup := &strictSharingSchedulingCleanup{}
	fixture := &strictSharingReadonlyFixture{env: env, cleanup: cleanup, profile: profile}
	defer func() {
		if fixture.cleaned {
			return
		}
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := strictSharingSchedulingCleanupRun(cleanupCtx, t, cleanup); err != nil {
			t.Errorf("19h.9d %s deferred cleanup: %v", profile.name, err)
		}
	}()
	mount, err := strictSharingReadonlySetup(ctx, t, env, cleanup, profile)
	if err != nil {
		return err
	}
	fixture.mount = mount
	fixture.uid = cleanup.flow.token + "@caldavtest.local"
	switch profile.operation {
	case "PUT-create":
		err = strictSharingReadonlyCreate(ctx, t, fixture)
	case "PUT-overwrite":
		err = strictSharingReadonlyOverwrite(ctx, t, fixture)
	case "DELETE":
		err = strictSharingReadonlyDelete(ctx, t, fixture)
	case "MOVE":
		err = strictSharingReadonlyMove(ctx, t, fixture)
	case "COPY":
		err = strictSharingReadonlyCopy(ctx, t, fixture)
	default:
		err = fmt.Errorf("unknown read-only operation %q", profile.operation)
	}
	if err != nil {
		return err
	}
	if err := strictSharingSchedulingCleanupRun(ctx, t, cleanup); err != nil {
		t.Errorf("19h.9d %s cleanup: %v", profile.name, err)
		return err
	}
	fixture.cleaned = true
	return nil
}

func strictSharingReadonlyRun(ctx context.Context, t *harness.T) error {
	sharing, err := strictSharingNotificationEnvironmentDiscover(ctx, t)
	if err != nil {
		return err
	}
	for _, profile := range strictSharingReadonlyProfiles() {
		if err := strictSharingReadonlyProfileRun(ctx, t, sharing, profile); err != nil {
			return err
		}
	}
	return nil
}
