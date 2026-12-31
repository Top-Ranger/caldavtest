package groups

import (
	"context"
	"fmt"
	"net/http"
	"reflect"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

type strictPrivateEventsMethodBaseline struct {
	acl        []string
	privileges strictPrivateEventsPublicPrivileges
}

type strictPrivateEventsMethodFixture struct {
	sharing   strictPrivateEventsNonPublicFixture
	objects   map[string]*strictPrivateEventsConfidentialObject
	order     []string
	baselines map[string]strictPrivateEventsMethodBaseline
}

func strictPrivateEventsMethodSetup(ctx context.Context, t *harness.T) (*strictPrivateEventsMethodFixture, error) {
	sharing, err := strictPrivateEventsNonPublicSetupLabel(ctx, t, "19j.5a", "strict-private-events-method-matrix")
	if err != nil {
		return nil, err
	}
	return &strictPrivateEventsMethodFixture{
		sharing:   sharing,
		objects:   map[string]*strictPrivateEventsConfidentialObject{},
		baselines: map[string]strictPrivateEventsMethodBaseline{},
	}, nil
}

func strictPrivateEventsMethodStore(ctx context.Context, t *harness.T, fixture *strictPrivateEventsMethodFixture, access string, disposable bool) (*strictPrivateEventsConfidentialObject, error) {
	kind := "main"
	if disposable {
		kind = "disposable"
	}
	name := strings.ToLower(access) + "-" + kind
	path := fixture.sharing.calendar + "/" + name + ".ics"
	absolute := "/" + path
	if err := strictNotificationAbsent(ctx, t.Client, absolute); err != nil {
		return nil, err
	}
	uid := t.Fixtures.Path("method-"+name) + "@caldavtest.local"
	secret := t.Fixtures.Path("method-" + name + "-secret")
	object := &strictPrivateEventsConfidentialObject{
		component: "VEVENT",
		name:      name,
		path:      path,
		absolute:  absolute,
		uid:       uid,
		access:    access,
		secret:    secret,
		body:      strictPrivateEventsMethodDocument(uid, access, secret),
	}
	t.Fixtures.Track(path)
	response, err := t.Fixtures.Request(ctx, http.MethodPut, path, object.body, map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
	if err != nil {
		return nil, err
	}
	label := "19j.5a owner " + access + " " + kind + " create"
	t.Notef("%s returned HTTP %d", label, response.Status)
	if response.Status == http.StatusBadRequest || response.Status == http.StatusForbidden || response.Status == http.StatusMethodNotAllowed || response.Status == http.StatusConflict || response.Status == http.StatusPreconditionFailed || response.Status == 413 || response.Status == http.StatusUnsupportedMediaType || response.Status == http.StatusNotImplemented {
		return nil, fmt.Errorf("%s returned HTTP %d: %w", label, response.Status, fixtures.ErrUnsupported)
	}
	if response.Status < 200 || response.Status >= 300 {
		return nil, strictPrivateEventsFailure(t, "%s returned HTTP %d", label, response.Status)
	}
	stored, err := strictPrivateEventsConfidentialOwnerRead(ctx, t, object, label+" read-back")
	if err != nil {
		return nil, err
	}
	object.body = stored
	object.filtered, err = strictPrivateEventsMethodFiltered(stored, access)
	if err != nil {
		return nil, fmt.Errorf("19j.5a could not derive the expected %s filtered fixture: %w", access, err)
	}
	if !disposable {
		fixture.objects[access] = object
		fixture.order = append(fixture.order, access)
	}
	return object, nil
}

func strictPrivateEventsMethodSetMarker(ctx context.Context, t *harness.T, object *strictPrivateEventsConfidentialObject) error {
	label := "19j.5a owner " + object.access + " marker setup"
	response, err := t.Fixtures.RequestNoRedirect(ctx, "PROPPATCH", object.path, strictPrivateEventsPrivateMarkerBody("baseline"), map[string]string{"Content-Type": "application/xml; charset=utf-8"})
	if err != nil {
		return err
	}
	strictNoteStatus(t, label, response)
	if response.Status == http.StatusForbidden || response.Status == http.StatusMethodNotAllowed || response.Status == http.StatusConflict || response.Status == http.StatusNotImplemented {
		return fmt.Errorf("%s returned HTTP %d: %w", label, response.Status, fixtures.ErrUnsupported)
	}
	if response.Status != http.StatusMultiStatus {
		return strictPrivateEventsFailure(t, "%s returned HTTP %d", label, response.Status)
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		return strictPrivateEventsFailure(t, "%s returned malformed XML: %v", label, err)
	}
	responseNode := strictXMLResponse(root, object.absolute)
	marker := strictXMLProperty(responseNode, testNamespace, "private-marker", 200)
	if responseNode == nil || marker == nil || strings.TrimSpace(strictXMLText(marker)) != "baseline" {
		return strictPrivateEventsFailure(t, "%s did not read back baseline", label)
	}
	return nil
}

func strictPrivateEventsMethodEffective(privileges strictPrivateEventsPublicPrivileges) (bool, bool) {
	read, _ := strictPrivateEventsPublicEffective(privileges)
	write := privileges.names["write"] || privileges.names["all"] || privileges.names["write-content"] || privileges.names["write-properties"]
	return read, write
}

func strictPrivateEventsMethodCaptureBaseline(ctx context.Context, t *harness.T, fixture *strictPrivateEventsMethodFixture, object *strictPrivateEventsConfidentialObject) error {
	label := "19j.5a " + object.access + " object baseline"
	response, err := strictPrivateEventsPublicOwnerPropfind(ctx, t, object.absolute, label, "<D:resourcetype/>", `<X:private-marker xmlns:X="urn:caldavtest:test"/>`, "<D:acl/>")
	if err != nil {
		return strictPrivateEventsPublicSetupError(err)
	}
	resourcetype, err := strictPrivateEventsPublicProperty(t, response, davNamespace, "resourcetype", label+" resourcetype")
	if err != nil {
		return strictPrivateEventsPublicSetupError(err)
	}
	marker, err := strictPrivateEventsPublicProperty(t, response, testNamespace, "private-marker", label+" marker")
	if err != nil {
		return strictPrivateEventsPublicSetupError(err)
	}
	acl, err := strictPrivateEventsPublicProperty(t, response, davNamespace, "acl", label+" ACL")
	if err != nil {
		return strictPrivateEventsPublicSetupError(err)
	}
	if resourcetype == nil || marker == nil || strings.TrimSpace(strictXMLText(marker)) != "baseline" {
		return strictPrivateEventsFailure(t, "%s did not preserve resourcetype and marker baseline", label)
	}
	canonicalACL, err := strictPrivateEventsPublicACECanonicals(acl)
	if err != nil {
		return err
	}
	privileges, err := strictPrivateEventsPublicPrivilegesRead(ctx, t, object.absolute, label+" privileges")
	if err != nil {
		return strictPrivateEventsPublicSetupError(err)
	}
	read, write := strictPrivateEventsMethodEffective(privileges)
	if !read || write {
		return strictPrivateEventsFailure(t, "%s effective read = %t and write = %t, want read without write", label, read, write)
	}
	fixture.baselines[object.access] = strictPrivateEventsMethodBaseline{acl: canonicalACL, privileges: privileges}
	return nil
}

func strictPrivateEventsMethodOwnerState(ctx context.Context, t *harness.T, fixture *strictPrivateEventsMethodFixture, object *strictPrivateEventsConfidentialObject, label string) error {
	valid := true
	baseline := fixture.baselines[object.access]
	if _, err := strictPrivateEventsConfidentialOwnerRead(ctx, t, object, label); err != nil {
		valid = false
	}
	response, err := strictPrivateEventsPublicOwnerPropfind(ctx, t, object.absolute, label+" owner PROPFIND", "<D:resourcetype/>", `<X:private-marker xmlns:X="urn:caldavtest:test"/>`, "<D:acl/>")
	if err != nil {
		t.Errorf("%s owner PROPFIND failed: %v", label, err)
		valid = false
	} else {
		resourcetype := strictXMLProperty(response, davNamespace, "resourcetype", 200)
		marker := strictXMLProperty(response, testNamespace, "private-marker", 200)
		acl := strictXMLProperty(response, davNamespace, "acl", 200)
		if resourcetype == nil || marker == nil || strings.TrimSpace(strictXMLText(marker)) != "baseline" || acl == nil {
			t.Errorf("%s owner PROPFIND did not preserve resourcetype, marker, and ACL", label)
			valid = false
		} else {
			actual, canonicalErr := strictPrivateEventsPublicACECanonicals(acl)
			if canonicalErr != nil {
				t.Errorf("%s object ACL: %v", label, canonicalErr)
				valid = false
			} else if !reflect.DeepEqual(actual, baseline.acl) {
				t.Errorf("%s changed the object ACL baseline", label)
				valid = false
			}
		}
	}
	privileges, err := strictPrivateEventsPublicPrivilegesRead(ctx, t, object.absolute, label+" object privileges")
	if err != nil {
		t.Errorf("%s object privileges failed: %v", label, err)
		valid = false
	} else {
		read, write := strictPrivateEventsMethodEffective(privileges)
		if !read || write {
			t.Errorf("%s effective read = %t and write = %t, want read without write", label, read, write)
			valid = false
		}
		if !reflect.DeepEqual(privileges.canonical, baseline.privileges.canonical) {
			t.Errorf("%s changed the object effective privilege baseline", label)
			valid = false
		}
	}
	if err := strictPrivateEventsPublicVerifyState(ctx, t, fixture.sharing.collection, label+" collection state", fixture.sharing.expectedACL, fixture.sharing.privileges); err != nil {
		valid = false
	}
	if !valid {
		return fmt.Errorf("%s owner state verification failed", label)
	}
	return nil
}

func strictPrivateEventsMethodSecrets(t *harness.T, label string, body []byte, objects []*strictPrivateEventsConfidentialObject) bool {
	valid := true
	for _, object := range objects {
		if object != nil && object.secret != "" && strings.Contains(string(body), object.secret) {
			t.Errorf("%s leaked private marker %q", label, object.secret)
			valid = false
		}
	}
	return valid
}

func strictPrivateEventsMethodRead(ctx context.Context, t *harness.T, fixture *strictPrivateEventsMethodFixture, object *strictPrivateEventsConfidentialObject) error {
	label := "19j.5a non-owner " + object.access + " GET"
	response, err := strictPrivateEventsPublicSecondRequest(ctx, t, http.MethodGet, object.absolute, nil, nil)
	if err != nil {
		return err
	}
	strictNoteStatus(t, label, response)
	if response.Status != http.StatusOK {
		return strictPrivateEventsFailure(t, "%s returned HTTP %d", label, response.Status)
	}
	secretsValid := strictPrivateEventsMethodSecrets(t, label, response.Body, strictPrivateEventsMethodObjects(fixture))
	dataErr := strictPrivateEventsMethodCheckData(t, label, response.Body, object)
	if dataErr != nil {
		return dataErr
	}
	if !secretsValid {
		return fmt.Errorf("%s data validation failed", label)
	}
	return nil
}

func strictPrivateEventsMethodPropfind(ctx context.Context, t *harness.T, fixture *strictPrivateEventsMethodFixture, object *strictPrivateEventsConfidentialObject) error {
	label := "19j.5a non-owner " + object.access + " PROPFIND"
	body := dav.PropfindBody(false, "<D:resourcetype/>", `<X:private-marker xmlns:X="urn:caldavtest:test"/>`)
	response, err := strictPrivateEventsPublicSecondRequest(ctx, t, "PROPFIND", object.absolute, body, map[string]string{"Depth": "0", "Content-Type": "application/xml; charset=utf-8"})
	if err != nil {
		return err
	}
	strictNoteStatus(t, label, response)
	if response.Status != http.StatusMultiStatus {
		return strictPrivateEventsFailure(t, "%s returned HTTP %d, want normal read success", label, response.Status)
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		return strictPrivateEventsFailure(t, "%s returned malformed XML: %v", label, err)
	}
	valid := true
	responses := strictXMLChildren(root, davNamespace, "response")
	responseNode := strictXMLResponse(root, object.absolute)
	if len(responses) != 1 || responseNode == nil {
		t.Errorf("%s returned %d responses or omitted the exact object target", label, len(responses))
		valid = false
	}
	if strictXMLDescendant(root, caldavNamespace, "calendar-data") != nil {
		t.Errorf("%s returned CALDAV:calendar-data, which is not a WebDAV property", label)
		valid = false
	}
	if !strictPrivateEventsMethodSecrets(t, label, response.Body, strictPrivateEventsMethodObjects(fixture)) {
		valid = false
	}
	if responseNode != nil {
		resourcetype := strictXMLProperty(responseNode, davNamespace, "resourcetype", 200)
		marker := strictXMLProperty(responseNode, testNamespace, "private-marker", 200)
		if resourcetype == nil || marker == nil || strings.TrimSpace(strictXMLText(marker)) != "baseline" {
			t.Errorf("%s did not return the requested resourcetype and unchanged marker", label)
			valid = false
		}
	}
	if !valid {
		return fmt.Errorf("%s validation failed", label)
	}
	return nil
}

func strictPrivateEventsMethodDenial(ctx context.Context, t *harness.T, fixture *strictPrivateEventsMethodFixture, object *strictPrivateEventsConfidentialObject, operation string) error {
	label := "19j.5a non-owner " + object.access + " " + operation
	var responseStatus int
	var responseBody []byte
	var requestBody []byte
	var err error
	if operation == "PUT" {
		requestBody = strictPrivateEventsMethodDocument(object.uid, "PUBLIC", "method-attacker-"+object.secret)
		var response *client.Response
		response, err = strictPrivateEventsPublicSecondRequest(ctx, t, http.MethodPut, object.absolute, requestBody, map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
		if response != nil {
			responseStatus = response.Status
			responseBody = response.Body
		}
	} else {
		requestBody = strictPrivateEventsPrivateMarkerBody("attacker")
		var response *client.Response
		response, err = strictPrivateEventsPublicSecondRequest(ctx, t, "PROPPATCH", object.absolute, requestBody, map[string]string{"Content-Type": "application/xml; charset=utf-8"})
		if response != nil {
			responseStatus = response.Status
			responseBody = response.Body
		}
	}
	if err != nil {
		return err
	}
	strictNoteStatus(t, label, &client.Response{Status: responseStatus, Body: responseBody})
	privileges := []string{"write", "write-properties"}
	if operation == "PUT" {
		privileges = []string{"write", "write-content"}
	}
	alternatives := []strictPrivateEventsPrivatePrivilege{}
	for _, privilege := range privileges {
		alternatives = append(alternatives, strictPrivateEventsPrivatePrivilege{targets: []string{object.absolute}, space: davNamespace, local: privilege})
	}
	denialErr := strictPrivateEventsPrivateDenial(t, label, object.uid, responseStatus, responseBody, requestBody, alternatives, operation == "PROPPATCH")
	secretsValid := strictPrivateEventsMethodSecrets(t, label, responseBody, strictPrivateEventsMethodObjects(fixture))
	stateErr := strictPrivateEventsMethodOwnerState(ctx, t, fixture, object, label+" owner state")
	if denialErr != nil || stateErr != nil || !secretsValid {
		return fmt.Errorf("%s denial or owner state validation failed", label)
	}
	return nil
}

func strictPrivateEventsMethodObjects(fixture *strictPrivateEventsMethodFixture) []*strictPrivateEventsConfidentialObject {
	objects := []*strictPrivateEventsConfidentialObject{}
	for _, access := range fixture.order {
		objects = append(objects, fixture.objects[access])
	}
	return objects
}

func strictPrivateEventsMethodFreeBusy(ctx context.Context, t *harness.T, fixture *strictPrivateEventsMethodFixture, object *strictPrivateEventsConfidentialObject) error {
	temporary := &strictPrivateEventsConfidentialFixture{collection: fixture.sharing.collection, objects: strictPrivateEventsMethodObjects(fixture)}
	label := "19j.5a non-owner " + object.access + " free-busy-query"
	if err := strictPrivateEventsConfidentialFreeBusyLabel(ctx, t, temporary, label); err != nil {
		return err
	}
	_, err := strictPrivateEventsConfidentialOwnerRead(ctx, t, object, label+" owner read-back")
	return err
}

func strictPrivateEventsMethodDelete(ctx context.Context, t *harness.T, fixture *strictPrivateEventsMethodFixture, object *strictPrivateEventsConfidentialObject) error {
	disposable, err := strictPrivateEventsMethodStore(ctx, t, fixture, object.access, true)
	if err != nil {
		return err
	}
	label := "19j.5a non-owner " + object.access + " DELETE"
	response, err := strictPrivateEventsPublicSecondRequest(ctx, t, http.MethodDelete, disposable.absolute, nil, nil)
	if err != nil {
		return err
	}
	strictNoteStatus(t, label, response)
	if response.Status < 200 || response.Status >= 300 {
		return strictPrivateEventsFailure(t, "%s returned HTTP %d despite parent unbind access", label, response.Status)
	}
	objects := strictPrivateEventsMethodObjects(fixture)
	objects = append(objects, disposable)
	if !strictPrivateEventsMethodSecrets(t, label, response.Body, objects) {
		return fmt.Errorf("%s response data validation failed", label)
	}
	if err := strictNotificationAbsent(ctx, t.Client, disposable.absolute); err != nil {
		return strictPrivateEventsFailure(t, "%s left a residual object: %v", label, err)
	}
	return strictPrivateEventsMethodOwnerState(ctx, t, fixture, object, label+" main object state")
}

func strictPrivateEventsMethodFinalMembership(ctx context.Context, t *harness.T, fixture *strictPrivateEventsMethodFixture) error {
	members, err := strictSharingSchedulingMembers(ctx, t.Client, fixture.sharing.collection)
	if err != nil {
		return err
	}
	valid := true
	if len(members) != len(fixture.objects) {
		t.Errorf("19j.5a final membership count = %d, want %d", len(members), len(fixture.objects))
		valid = false
	}
	for _, object := range fixture.objects {
		if !members[object.absolute] {
			t.Errorf("19j.5a final membership omitted %s", object.absolute)
			valid = false
		}
	}
	if !valid {
		return fmt.Errorf("19j.5a final membership differs")
	}
	return nil
}

func strictPrivateEventsMethodRun(ctx context.Context, t *harness.T) error {
	fixture, err := strictPrivateEventsMethodSetup(ctx, t)
	if err != nil {
		return err
	}
	for _, access := range []string{"CONFIDENTIAL", "RESTRICTED"} {
		object, err := strictPrivateEventsMethodStore(ctx, t, fixture, access, false)
		if err != nil {
			return err
		}
		if err := strictPrivateEventsMethodSetMarker(ctx, t, object); err != nil {
			return err
		}
		if err := strictPrivateEventsMethodCaptureBaseline(ctx, t, fixture, object); err != nil {
			return err
		}
		if err := strictPrivateEventsMethodRead(ctx, t, fixture, object); err != nil {
			return err
		}
		if err := strictPrivateEventsMethodPropfind(ctx, t, fixture, object); err != nil {
			return err
		}
		if err := strictPrivateEventsMethodDenial(ctx, t, fixture, object, "PUT"); err != nil {
			return err
		}
		if err := strictPrivateEventsMethodDenial(ctx, t, fixture, object, "PROPPATCH"); err != nil {
			return err
		}
		if err := strictPrivateEventsMethodFreeBusy(ctx, t, fixture, object); err != nil {
			return err
		}
		if err := strictPrivateEventsMethodDelete(ctx, t, fixture, object); err != nil {
			return err
		}
	}
	for _, access := range fixture.order {
		if err := strictPrivateEventsMethodOwnerState(ctx, t, fixture, fixture.objects[access], "19j.5a final "+access+" state"); err != nil {
			return err
		}
	}
	if err := strictPrivateEventsMethodFinalMembership(ctx, t, fixture); err != nil {
		return err
	}
	t.Notef("19j.5a completed CONFIDENTIAL and RESTRICTED non-owner GET, PROPFIND, PUT, PROPPATCH, free-busy-query, and DELETE method controls")
	return nil
}

func strictPrivateEventsMethodCase() harness.Case {
	return harness.Case{
		ID: "19j.5a-non-owner-method-matrix", Group: "private-events", Kind: harness.Negative,
		Requires: []string{"calendar-access", "calendarserver-private-events", "acl"}, RequiresFunc: strictPrivateEventsPublicRequired,
		SkipDetail: "calendar access, ACL, second user, current principal, or calendarserver-private-events not advertised",
		Run:        strictPrivateEventsMethodRun,
	}
}
